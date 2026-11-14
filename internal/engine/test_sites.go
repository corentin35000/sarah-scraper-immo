package engine

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"immo-scraper/internal/fetch"
	"immo-scraper/internal/model"
	"immo-scraper/internal/sites"
)

// Rapport : résultat du test complet d'un site (commande -test), sans base ni Telegram.
type Rapport struct {
	Site       string
	Recherches int // listes de résultats parcourues (par département, type, code postal...)
	Pages      int // pages de résultats lues
	Lues       int // annonces distinctes trouvées sur le site
	Retenues   int // annonces qui passent les filtres de config.yaml
	Recentes   int // parmi les retenues : publiées depuis moins de age_max_jours
	SansDate   int // parmi les retenues : le site ne donne pas de date
	Motifs     map[string]int
	NbErreurs  int
	Erreurs    []string
	Exemples   []model.Listing
	Duree      time.Duration
}

var (
	reNombres    = regexp.MustCompile(`[0-9][0-9.,]*`)
	reParenthese = regexp.MustCompile(`\s*\(.*$`)
	reGuillemets = regexp.MustCompile(`"[^"]*"`)
)

// categorie regroupe les motifs de rejet : "prix 150000 € hors budget" -> "prix N € hors budget".
func categorie(motif string) string {
	motif = reGuillemets.ReplaceAllString(reParenthese.ReplaceAllString(motif, ""), "…")
	return strings.TrimSpace(reNombres.ReplaceAllString(motif, "N"))
}

// Tester lit TOUTES les pages de TOUTES les recherches d'un site, avec les mêmes règles de fin
// de liste que le fonctionnement normal, et applique les filtres. Rien n'est enregistré ni envoyé.
func (m *Moteur) Tester(ctx context.Context, s sites.Site) Rapport {
	cfg, filtre := m.Config()
	_, pause, maxPages := m.reglages(s)
	client := fetch.Nouveau(cfg.UserAgent, pause)
	q := sites.Requete{PrixMax: cfg.Filtres.PrixMax, SurfaceMin: int(cfg.Filtres.SurfaceMin), PiecesMin: cfg.Filtres.PiecesMin}
	rs := s.Recherches(filtre.Departements(), filtre.Types())
	if pz, ok := s.(sites.ParZones); ok {
		rs = pz.RecherchesZones(filtre.Zones())
	}
	r := Rapport{Site: s.Nom(), Recherches: len(rs), Motifs: map[string]int{}}
	debut := time.Now()
	vues := map[string]bool{}
	echecsDeSuite := 0 // un site injoignable : inutile d'essayer toutes ses recherches

recherches:
	for _, rech := range rs {
		dejaLues := map[string]bool{}
		for page := 1; page <= maxPages && ctx.Err() == nil; page++ {
			p, err := s.Page(ctx, client, rech, q, page)
			var he *fetch.ErreurHTTP
			if page > 1 && errors.As(err, &he) && (he.Statut == 404 || he.Statut == 410) {
				break
			}
			if err != nil {
				r.NbErreurs++
				if len(r.Erreurs) < 3 {
					r.Erreurs = append(r.Erreurs, err.Error())
				}
				echecsDeSuite++
				if echecsDeSuite >= 3 || (errors.As(err, &he) && (he.Statut == 403 || he.Statut == 429)) {
					break recherches
				}
				break
			}
			echecsDeSuite = 0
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
			r.Pages++
			for i := range p.Annonces {
				l := &p.Annonces[i]
				if vues[l.ID] {
					continue
				}
				vues[l.ID] = true
				r.Lues++
				res := filtre.Verifier(l)
				if !res.OK {
					r.Motifs[categorie(res.Motif)]++
					continue
				}
				r.Retenues++
				switch {
				case l.PublieLe.IsZero():
					r.SansDate++
				case m.Maintenant().Sub(l.PublieLe) <= ageMax(cfg):
					r.Recentes++
				}
				if len(r.Exemples) < 3 {
					r.Exemples = append(r.Exemples, *l)
				}
			}
			if !p.Suivante || len(p.Annonces) == 0 {
				break
			}
		}
	}
	r.Duree = time.Since(debut).Round(time.Second)
	return r
}
