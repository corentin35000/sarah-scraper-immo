// immo-scraper : surveille des sites d'agences immobilières et envoie les nouvelles
// annonces correspondant aux filtres de config.yaml sur Telegram.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"immo-scraper/internal/config"
	"immo-scraper/internal/engine"
	"immo-scraper/internal/fetch"
	"immo-scraper/internal/sites"
	"immo-scraper/internal/store"
	"immo-scraper/internal/telegram"
)

func main() {
	chemin := flag.String("config", "config/config.yaml", "chemin du fichier de configuration")
	check := flag.Bool("check", false, "teste chaque site (1re page de la 1re recherche) sans base ni Telegram, puis quitte")
	test := flag.Bool("test", false, "test complet : lit toutes les pages de chaque site et applique les filtres, sans base ni Telegram, puis quitte")
	seuls := flag.String("site", "", "avec -test ou -check : ne traiter que ces sites (noms séparés par des virgules)")
	uneFois := flag.Bool("once", false, "un seul passage sur chaque site, puis quitte")
	dryRun := flag.Bool("dry-run", false, "affiche les messages au lieu de les envoyer sur Telegram")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if *test {
		if err := testerSites(ctx, log, *chemin, *seuls); err != nil {
			log.Error("arrêt", "erreur", err)
			os.Exit(1)
		}
		return
	}
	if err := lancer(ctx, log, *chemin, *check, *uneFois, *dryRun); err != nil {
		log.Error("arrêt", "erreur", err)
		os.Exit(1)
	}
}

func lancer(ctx context.Context, log *slog.Logger, chemin string, check, uneFois, dryRun bool) error {
	env := config.LireEnv()

	var notif telegram.Notifieur = telegram.Console{}
	if !dryRun && !check {
		if env.TelegramToken == "" || env.TelegramChat == "" {
			return fmt.Errorf("TELEGRAM_BOT_TOKEN et TELEGRAM_CHAT_ID sont obligatoires (ou lancer avec -dry-run)")
		}
		notif = telegram.Nouveau(env.TelegramToken, env.TelegramChat)
	}

	var st store.Store = store.NouvelleMemoire()
	if env.DatabaseURL != "" && !check {
		pg, err := store.Ouvrir(ctx, env.DatabaseURL)
		if err != nil {
			return fmt.Errorf("connexion PostgreSQL : %w", err)
		}
		st = pg
	} else if !dryRun && !check {
		return fmt.Errorf("DATABASE_URL est obligatoire (sans base, les annonces seraient renvoyées à chaque redémarrage)")
	}
	defer st.Close()

	m, err := engine.Nouveau(chemin, st, notif, log)
	if err != nil {
		return err
	}
	cfg, filtre := m.Config()
	var actifs, depts []string
	for _, s := range m.Sites {
		if cfg.SiteActif(s.Nom()) {
			actifs = append(actifs, s.Nom())
		}
	}
	for _, d := range filtre.Departements() {
		depts = append(depts, d.Code)
	}
	log.Info("démarrage", "sites", strings.Join(actifs, ","), "departements", strings.Join(depts, ","),
		"prix_max", cfg.Filtres.PrixMax, "intervalle", cfg.Intervalle.D().String())

	if check {
		return verifierSites(ctx, m)
	}
	if !uneFois {
		msg := fmt.Sprintf("✅ <b>immo-scraper démarré</b>\n%d sites : %s\nDépartements : %s\nBudget max : %d €",
			len(actifs), strings.Join(actifs, ", "), strings.Join(depts, ", "), cfg.Filtres.PrixMax)
		if err := notif.Message(ctx, msg); err != nil {
			return fmt.Errorf("message de démarrage Telegram refusé (vérifier le jeton et le chat_id) : %w", err)
		}
	}
	m.Lancer(ctx, uneFois)
	return nil
}

// verifierSites : diagnostic rapide à lancer sur le VPS (« le site répond-il ? combien d'annonces lues ? »).
func verifierSites(ctx context.Context, m *engine.Moteur) error {
	cfg, filtre := m.Config()
	q := sites.Requete{PrixMax: cfg.Filtres.PrixMax, SurfaceMin: int(cfg.Filtres.SurfaceMin), PiecesMin: cfg.Filtres.PiecesMin}
	echecs := 0
	for _, s := range m.Sites {
		if !cfg.SiteActif(s.Nom()) {
			fmt.Printf("%-14s désactivé\n", s.Nom())
			continue
		}
		rs := s.Recherches(filtre.Departements(), filtre.Types())
		if pz, ok := s.(sites.ParZones); ok {
			rs = pz.RecherchesZones(filtre.Zones())
		}
		if len(rs) == 0 {
			fmt.Printf("%-14s hors zones (aucun de ses départements n'est dans config.yaml)\n", s.Nom())
			continue
		}
		c := fetch.Nouveau(cfg.UserAgent, time.Second)
		p, err := s.Page(ctx, c, rs[0], q, 1)
		if err != nil {
			echecs++
			fmt.Printf("%-14s ÉCHEC  %v\n", s.Nom(), err)
			continue
		}
		retenues := 0
		for i := range p.Annonces {
			if filtre.Verifier(&p.Annonces[i]).OK {
				retenues++
			}
		}
		etat := "OK    "
		if len(p.Annonces) == 0 {
			etat = "VIDE  "
			echecs++
		}
		fmt.Printf("%-14s %s recherche %-14s %3d annonces lues, %d passent les filtres\n", s.Nom(), etat, rs[0].Cle, len(p.Annonces), retenues)
		for i := 0; i < len(p.Annonces) && i < 2; i++ {
			l := p.Annonces[i]
			fmt.Printf("    id=%s  %s  %s %s  %d €  %.0f m²  %d p.  %s\n", l.ID, l.Type, l.CodePostal, l.Ville, l.Prix, l.Surface, l.Pieces, l.URL)
		}
	}
	if echecs > 0 {
		return fmt.Errorf("%d site(s) en échec ou sans annonce", echecs)
	}
	return nil
}

// testerSites : commande -test. Chaque site est parcouru en entier (toutes les recherches,
// toutes les pages) en parallèle des autres ; un bloc de résultat s'affiche dès qu'un site a fini.
func testerSites(ctx context.Context, log *slog.Logger, chemin, seuls string) error {
	m, err := engine.Nouveau(chemin, store.NouvelleMemoire(), telegram.Console{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		return err
	}
	cfg, filtre := m.Config()
	voulus := map[string]bool{}
	for _, n := range strings.Split(seuls, ",") {
		if n = strings.TrimSpace(n); n != "" {
			voulus[n] = true
		}
	}
	var depts []string
	for _, d := range filtre.Departements() {
		depts = append(depts, d.Code)
	}
	fmt.Printf("Test complet — départements %s, budget max %d €, surface min %.0f m², %d pièces min, %d chambres min\n",
		strings.Join(depts, ","), cfg.Filtres.PrixMax, cfg.Filtres.SurfaceMin, cfg.Filtres.PiecesMin, cfg.Filtres.ChambresMin)
	fmt.Println("Rien n'est enregistré en base ni envoyé sur Telegram. Les gros sites prennent plusieurs minutes.")
	fmt.Println()

	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		rapports []engine.Rapport
	)
	for _, s := range m.Sites {
		if len(voulus) > 0 && !voulus[s.Nom()] {
			continue
		}
		if len(voulus) == 0 && !cfg.SiteActif(s.Nom()) {
			continue
		}
		wg.Add(1)
		go func(s sites.Site) {
			defer wg.Done()
			r := m.Tester(ctx, s)
			mu.Lock()
			defer mu.Unlock()
			rapports = append(rapports, r)
			afficherRapport(r)
		}(s)
	}
	wg.Wait()

	sort.Slice(rapports, func(i, j int) bool { return rapports[i].Site < rapports[j].Site })
	fmt.Println()
	fmt.Printf("%-14s %-8s %6s %6s %8s %9s %6s %10s %8s %7s\n", "SITE", "ÉTAT", "RECH.", "PAGES", "ANNONCES", "RETENUES", "< 7 j", "SANS DATE", "ERREURS", "DURÉE")
	var total engine.Rapport
	echecs := 0
	for _, r := range rapports {
		fmt.Printf("%-14s %-8s %6d %6d %8d %9d %6d %10d %8d %7s\n", r.Site, etatRapport(r), r.Recherches, r.Pages, r.Lues, r.Retenues, r.Recentes, r.SansDate, r.NbErreurs, r.Duree)
		total.Pages += r.Pages
		total.Lues += r.Lues
		total.Retenues += r.Retenues
		total.Recentes += r.Recentes
		total.SansDate += r.SansDate
		total.NbErreurs += r.NbErreurs
		if e := etatRapport(r); e == "ÉCHEC" || e == "VIDE" {
			echecs++
		}
	}
	fmt.Printf("%-14s %-8s %6s %6d %8d %9d %6d %10d %8d\n", "TOTAL", "", "", total.Pages, total.Lues, total.Retenues, total.Recentes, total.SansDate, total.NbErreurs)
	if echecs > 0 {
		return fmt.Errorf("%d site(s) en échec ou sans annonce", echecs)
	}
	return nil
}

func etatRapport(r engine.Rapport) string {
	switch {
	case r.Recherches == 0:
		return "HORS ZONE"
	case r.Lues == 0 && r.NbErreurs > 0:
		return "ÉCHEC"
	case r.Lues == 0:
		return "VIDE"
	case r.NbErreurs > 0:
		return "PARTIEL"
	}
	return "OK"
}

func afficherRapport(r engine.Rapport) {
	fmt.Printf("%-14s %-8s %d recherches, %d pages, %d annonces lues, %d passent les filtres (%d de moins de 7 jours, %d sans date), %d erreur(s), %s\n",
		r.Site, etatRapport(r), r.Recherches, r.Pages, r.Lues, r.Retenues, r.Recentes, r.SansDate, r.NbErreurs, r.Duree)
	for _, e := range r.Erreurs {
		if len(e) > 200 {
			e = e[:200] + "…"
		}
		fmt.Printf("    erreur : %s\n", e)
	}
	type motif struct {
		texte string
		n     int
	}
	var motifs []motif
	for t, n := range r.Motifs {
		motifs = append(motifs, motif{t, n})
	}
	sort.Slice(motifs, func(i, j int) bool {
		return motifs[i].n > motifs[j].n || (motifs[i].n == motifs[j].n && motifs[i].texte < motifs[j].texte)
	})
	if len(motifs) > 4 {
		motifs = motifs[:4]
	}
	var parts []string
	for _, mo := range motifs {
		parts = append(parts, fmt.Sprintf("%d × %s", mo.n, mo.texte))
	}
	if len(parts) > 0 {
		fmt.Printf("    écartées : %s\n", strings.Join(parts, " ; "))
	}
	for _, l := range r.Exemples {
		fmt.Printf("    retenue  : id=%s  %s  %s %s  %d €  %.0f m²  %d p.  %s\n", l.ID, l.Type, l.CodePostal, l.Ville, l.Prix, l.Surface, l.Pieces, l.URL)
	}
}
