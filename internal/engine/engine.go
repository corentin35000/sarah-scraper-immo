// Package engine : ordonnanceur. Chaque site tourne dans sa propre boucle ; toutes les
// `intervalle` secondes il relit ses pages de résultats, filtre, dédoublonne et notifie.
package engine

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"immo-scraper/internal/config"
	"immo-scraper/internal/fetch"
	"immo-scraper/internal/filter"
	"immo-scraper/internal/model"
	"immo-scraper/internal/sites"
	"immo-scraper/internal/store"
	"immo-scraper/internal/telegram"
)

type etat struct {
	cfg    *config.Config
	filtre *filter.Filtre
}

type Moteur struct {
	Store      store.Store
	Notifieur  telegram.Notifieur
	Sites      []sites.Site
	Log        *slog.Logger
	Maintenant func() time.Time

	chemin string
	mtime  time.Time
	etat   atomic.Pointer[etat]
}

// Nouveau charge la configuration une première fois (erreur si elle est invalide).
func Nouveau(chemin string, st store.Store, n telegram.Notifieur, log *slog.Logger) (*Moteur, error) {
	m := &Moteur{Store: st, Notifieur: n, Sites: sites.Tous(), Log: log, Maintenant: time.Now, chemin: chemin}
	if err := m.recharger(); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *Moteur) recharger() error {
	cfg, err := config.Charger(m.chemin)
	if err != nil {
		return err
	}
	f, err := filter.Nouveau(cfg)
	if err != nil {
		return err
	}
	if info, err := os.Stat(m.chemin); err == nil {
		m.mtime = info.ModTime()
	}
	m.etat.Store(&etat{cfg: cfg, filtre: f})
	return nil
}

// Config renvoie la configuration actuellement appliquée.
func (m *Moteur) Config() (*config.Config, *filter.Filtre) {
	e := m.etat.Load()
	return e.cfg, e.filtre
}

// surveillerConfig recharge config.yaml dès qu'il est modifié : on change les filtres sans redémarrer.
func (m *Moteur) surveillerConfig(ctx context.Context) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			info, err := os.Stat(m.chemin)
			if err != nil || !info.ModTime().After(m.mtime) {
				continue
			}
			m.mtime = info.ModTime()
			if err := m.recharger(); err != nil {
				m.Log.Error("config.yaml modifié mais invalide : l'ancienne configuration reste active", "erreur", err)
			} else {
				m.Log.Info("config.yaml rechargé")
			}
		}
	}
}

func (m *Moteur) reglages(s sites.Site) (intervalle, pause time.Duration, maxPages int) {
	cfg, _ := m.Config()
	infos, sc := s.Infos(), cfg.Sites[s.Nom()]
	intervalle = max(cfg.Intervalle.D(), infos.IntervalleMin)
	if sc.Intervalle > 0 {
		intervalle = sc.Intervalle.D()
	}
	pause = max(cfg.Pause.D(), infos.PauseMin)
	if sc.Pause > 0 {
		pause = max(sc.Pause.D(), infos.PauseMin) // jamais en dessous de ce que demande le site
	}
	maxPages = 300
	if sc.MaxPages > 0 {
		maxPages = sc.MaxPages
	}
	return
}

// Lancer démarre une boucle par site et ne rend la main qu'à l'annulation du contexte.
// Avec uneFois=true, chaque site fait un seul passage.
func (m *Moteur) Lancer(ctx context.Context, uneFois bool) {
	if !uneFois {
		go m.surveillerConfig(ctx)
	}
	var wg sync.WaitGroup
	for _, s := range m.Sites {
		wg.Add(1)
		go func(s sites.Site) {
			defer wg.Done()
			for {
				debut := time.Now()
				cfg, _ := m.Config()
				intervalle, _, _ := m.reglages(s)
				if cfg.SiteActif(s.Nom()) {
					m.Passage(ctx, s)
				}
				if uneFois {
					return
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(max(time.Until(debut.Add(intervalle)), time.Second)):
				}
			}
		}(s)
	}
	wg.Wait()
}

// Bilan d'un passage sur un site.
type Bilan struct {
	Pages, Lues, Nouvelles, Envoyees, Erreurs int
}

// Passage parcourt toutes les recherches d'un site une fois.
func (m *Moteur) Passage(ctx context.Context, s sites.Site) Bilan {
	cfg, filtre := m.Config()
	_, pause, maxPages := m.reglages(s)
	client := fetch.Nouveau(cfg.UserAgent, pause)
	q := sites.Requete{PrixMax: cfg.Filtres.PrixMax, SurfaceMin: int(cfg.Filtres.SurfaceMin), PiecesMin: cfg.Filtres.PiecesMin}
	log := m.Log.With("site", s.Nom())
	debut := time.Now()
	var b Bilan

	rs := s.Recherches(filtre.Departements(), filtre.Types())
	if pz, ok := s.(sites.ParZones); ok {
		rs = pz.RecherchesZones(filtre.Zones())
	}
recherches:
	for _, r := range rs {
		amorcee, err := m.Store.Amorcee(ctx, s.Nom(), r.Cle)
		if err != nil {
			log.Error("base de données", "erreur", err)
			b.Erreurs++
			break
		}
		complet := true
		dejaLues := map[string]bool{} // identifiants lus pendant ce passage, pour repérer une page répétée
		for page := 1; page <= maxPages; page++ {
			if ctx.Err() != nil {
				return b
			}
			p, err := s.Page(ctx, client, r, q, page)
			var fin *fetch.ErreurHTTP
			if page > 1 && errors.As(err, &fin) && (fin.Statut == 404 || fin.Statut == 410) {
				break // page au-delà de la dernière : fin normale de la liste
			}
			if err != nil {
				b.Erreurs++
				complet = false
				log.Warn("page non lue", "recherche", r.Cle, "page", page, "erreur", err)
				var he *fetch.ErreurHTTP
				if errors.As(err, &he) && (he.Statut == 403 || he.Statut == 429) {
					log.Warn("le site refuse les requêtes : passage interrompu, nouvel essai au prochain cycle")
					break recherches
				}
				break
			}
			// Certains sites resservent la page 1 (ou la dernière) quand on dépasse la fin :
			// une page sans aucun identifiant inédit marque la fin de la liste.
			inedites := 0
			for i := range p.Annonces {
				if !dejaLues[p.Annonces[i].ID] {
					dejaLues[p.Annonces[i].ID] = true
					inedites++
				}
			}
			if page > 1 && inedites == 0 {
				break
			}
			b.Pages++
			b.Lues += inedites
			nouvelles, recentes := 0, 0
			for i := range p.Annonces {
				l := &p.Annonces[i]
				nouvelle, envoyee := m.traiter(ctx, s, client, filtre, cfg, l, amorcee)
				if nouvelle {
					nouvelles++
				}
				if envoyee {
					b.Envoyees++
				}
				if l.PublieLe.IsZero() || m.Maintenant().Sub(l.PublieLe) <= ageMax(cfg) {
					recentes++
				}
			}
			b.Nouvelles += nouvelles
			if !p.Suivante || len(p.Annonces) == 0 {
				break
			}
			// Résultats du plus récent au plus ancien : inutile d'aller plus loin si toute la
			// page est déjà connue, ou si tout y est plus vieux que age_max_jours.
			if s.Infos().TriParDate && ((amorcee && nouvelles == 0) || recentes == 0) {
				break
			}
		}
		if complet && !amorcee {
			if err := m.Store.MarquerAmorcee(ctx, s.Nom(), r.Cle); err != nil {
				log.Error("base de données", "erreur", err)
			}
		}
	}
	niveau := slog.LevelInfo
	if b.Lues == 0 {
		niveau = slog.LevelWarn // 0 annonce lue = le site bloque ou a changé de structure
	}
	log.Log(ctx, niveau, "passage terminé", "pages", b.Pages, "annonces_lues", b.Lues, "nouvelles", b.Nouvelles,
		"envoyees", b.Envoyees, "erreurs", b.Erreurs, "duree", time.Since(debut).Round(time.Millisecond).String())
	return b
}

func ageMax(cfg *config.Config) time.Duration {
	return time.Duration(cfg.Filtres.AgeMaxJours) * 24 * time.Hour
}

// traiter décide du sort d'une annonce. Renvoie (jamais vue avant, envoyée sur Telegram).
func (m *Moteur) traiter(ctx context.Context, s sites.Site, client *fetch.Client, filtre *filter.Filtre, cfg *config.Config, l *model.Listing, amorcee bool) (nouvelle, envoyee bool) {
	log := m.Log.With("site", s.Nom(), "id", l.ID)
	connu, trouve, err := m.Store.Etat(ctx, l.Site, l.ID)
	if err != nil {
		log.Error("base de données", "erreur", err)
		return false, false
	}
	// Déjà vue : on n'y revient que si elle avait été écartée et que son prix a changé
	// (une baisse de prix peut la faire entrer dans le budget).
	if trouve && !(connu.Statut == store.Ecartee && connu.Prix != l.Prix) {
		return false, false
	}
	noter := func(statut, motif string) {
		if err := m.Store.Enregistrer(ctx, l, statut, motif); err != nil {
			log.Error("base de données", "erreur", err)
		}
	}

	res := filtre.Verifier(l)
	if !res.OK {
		noter(store.Ecartee, res.Motif)
		return !trouve, false
	}
	// Âge : date de publication si le site la donne, sinon date à laquelle on l'a vue la 1re fois.
	switch {
	case !l.PublieLe.IsZero():
		if m.Maintenant().Sub(l.PublieLe) > ageMax(cfg) {
			noter(store.Ancienne, "publiée le "+l.PublieLe.Format("2006-01-02"))
			return !trouve, false
		}
	case trouve:
		if m.Maintenant().Sub(connu.PremiereVue) > ageMax(cfg) {
			noter(store.Ancienne, "vue pour la première fois le "+connu.PremiereVue.Format("2006-01-02"))
			return false, false
		}
	case !amorcee:
		// Premier passage sur cette recherche et pas de date : impossible de savoir si
		// l'annonce a moins de 7 jours. On la mémorise sans l'envoyer.
		noter(store.Initiale, "présente au premier passage")
		return true, false
	}

	if d, ok := s.(sites.Detailleur); ok {
		if err := d.Detail(ctx, client, l); err != nil {
			log.Warn("fiche détaillée non lue (annonce envoyée avec les infos de la liste)", "erreur", err)
		} else if res = filtre.Verifier(l); !res.OK {
			noter(store.Ecartee, res.Motif)
			return !trouve, false
		}
	}
	if cfg.DedoublonSite {
		if deja, err := m.Store.DejaEnvoyee(ctx, l.Empreinte(), l.Site); err == nil && deja {
			noter(store.Doublon, "même bien déjà envoyé via un autre site")
			return !trouve, false
		}
	}
	if err := m.Notifieur.Envoyer(ctx, l, res.AVerifier); err != nil {
		// Rien n'est enregistré : l'annonce sera retentée au prochain passage.
		log.Error("envoi Telegram impossible, nouvel essai au prochain passage", "erreur", err)
		return !trouve, false
	}
	noter(store.Envoyee, "")
	log.Info("annonce envoyée", "ville", l.Ville, "prix", l.Prix, "url", l.URL)
	return !trouve, true
}
