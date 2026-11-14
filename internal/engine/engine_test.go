package engine

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"immo-scraper/internal/fetch"
	"immo-scraper/internal/geo"
	"immo-scraper/internal/model"
	"immo-scraper/internal/sites"
	"immo-scraper/internal/store"
)

// fauxSite : un site dont on contrôle les pages de résultats.
type fauxSite struct {
	nom    string
	infos  sites.Infos
	pages  [][]model.Listing
	appels []int  // numéros de page demandés
	fin    string // au-delà de la dernière page : "" = page vide, "boucle" = la page 1 revient, "404" = erreur HTTP 404
}

func (f *fauxSite) Nom() string        { return f.nom }
func (f *fauxSite) Label() string      { return strings.ToUpper(f.nom) }
func (f *fauxSite) Infos() sites.Infos { return f.infos }
func (f *fauxSite) Recherches(d []geo.Departement, _ []string) []sites.Recherche {
	return []sites.Recherche{{Cle: "14", Dept: d[0]}}
}
func (f *fauxSite) Page(_ context.Context, _ *fetch.Client, _ sites.Recherche, _ sites.Requete, page int) (sites.Page, error) {
	f.appels = append(f.appels, page)
	if page > len(f.pages) {
		switch f.fin {
		case "boucle":
			return sites.Page{Annonces: append([]model.Listing(nil), f.pages[0]...), Suivante: true}, nil
		case "404":
			return sites.Page{}, &fetch.ErreurHTTP{Statut: 404, URL: "page au-delà de la fin"}
		}
		return sites.Page{}, nil
	}
	return sites.Page{Annonces: append([]model.Listing(nil), f.pages[page-1]...), Suivante: page < len(f.pages) || f.fin != ""}, nil
}

type fauxNotifieur struct {
	envoyes []string
	echec   bool
}

func (n *fauxNotifieur) Envoyer(_ context.Context, l *model.Listing, _ []string) error {
	if n.echec {
		return errors.New("telegram indisponible")
	}
	n.envoyes = append(n.envoyes, l.Site+":"+l.ID)
	return nil
}
func (n *fauxNotifieur) Message(context.Context, string) error { return nil }

func annonce(site, id string, prix int, publie time.Time) model.Listing {
	l := model.Nouveau(site, site)
	l.ID, l.Type, l.Ville, l.CodePostal = id, model.Maison, "Lisieux", "14100"
	l.Prix, l.Surface, l.Pieces, l.Chambres = prix, 80+float64(len(id)), 4, 2
	l.Jardin, l.DPE, l.PublieLe = model.Oui, "D", publie
	l.URL = "https://exemple.test/" + id
	return l
}

const configTest = `
intervalle: 60s
pause_entre_requetes: 1ms
filtres: {prix_max: 135000, surface_min: 50, pieces_min: 3, chambres_min: 2, age_max_jours: 7}
zones: [{departement: "14"}]
`

// magasins : mémoire toujours ; PostgreSQL si TEST_DATABASE_URL est défini.
func magasins(t *testing.T) map[string]func() store.Store {
	m := map[string]func() store.Store{"memoire": func() store.Store { return store.NouvelleMemoire() }}
	if dsn := os.Getenv("TEST_DATABASE_URL"); dsn != "" {
		m["postgres"] = func() store.Store {
			pg, err := store.Ouvrir(context.Background(), dsn)
			if err != nil {
				t.Fatal(err)
			}
			db, _ := sql.Open("postgres", dsn)
			defer db.Close()
			if _, err := db.Exec(`TRUNCATE annonces, recherches`); err != nil {
				t.Fatal(err)
			}
			return pg
		}
	}
	return m
}

func moteur(t *testing.T, st store.Store, n *fauxNotifieur, ss ...sites.Site) *Moteur {
	t.Helper()
	chemin := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(chemin, []byte(configTest), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Nouveau(chemin, st, n, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	m.Sites = ss
	return m
}

func verifier(t *testing.T, quoi string, n *fauxNotifieur, attendu ...string) {
	t.Helper()
	if strings.Join(n.envoyes, ",") != strings.Join(attendu, ",") {
		t.Errorf("%s : envoyés %v, attendu %v", quoi, n.envoyes, attendu)
	}
}

func TestMoteur(t *testing.T) {
	ctx := context.Background()
	sansDate := time.Time{}
	hier := time.Now().Add(-24 * time.Hour)
	vieux := time.Now().Add(-10 * 24 * time.Hour)

	for nom, ouvrir := range magasins(t) {
		t.Run(nom+"/site sans date : rien au 1er passage, puis seulement les nouveautés, jamais deux fois", func(t *testing.T) {
			st, n := ouvrir(), &fauxNotifieur{}
			defer st.Close()
			s := &fauxSite{nom: "sansdate", pages: [][]model.Listing{{annonce("sansdate", "A", 100000, sansDate), annonce("sansdate", "B", 110000, sansDate)}}}
			m := moteur(t, st, n, s)
			m.Passage(ctx, s)
			verifier(t, "1er passage (amorçage)", n)
			s.pages[0] = append([]model.Listing{annonce("sansdate", "C", 120000, sansDate)}, s.pages[0]...)
			m.Passage(ctx, s)
			verifier(t, "2e passage", n, "sansdate:C")
			m.Passage(ctx, s)
			m.Passage(ctx, s)
			verifier(t, "passages suivants : pas de renvoi", n, "sansdate:C")
		})

		t.Run(nom+"/site daté : les annonces de moins de 7 jours partent dès le 1er passage", func(t *testing.T) {
			st, n := ouvrir(), &fauxNotifieur{}
			defer st.Close()
			s := &fauxSite{nom: "date", pages: [][]model.Listing{{annonce("date", "R", 100000, hier), annonce("date", "V", 100000, vieux), annonce("date", "CHER", 200000, hier)}}}
			m := moteur(t, st, n, s)
			m.Passage(ctx, s)
			m.Passage(ctx, s)
			verifier(t, "récente oui, vieille non, hors budget non", n, "date:R")
		})

		t.Run(nom+"/échec Telegram : l'annonce est retentée au passage suivant", func(t *testing.T) {
			st, n := ouvrir(), &fauxNotifieur{echec: true}
			defer st.Close()
			s := &fauxSite{nom: "panne", pages: [][]model.Listing{{annonce("panne", "X", 100000, hier)}}}
			m := moteur(t, st, n, s)
			m.Passage(ctx, s)
			verifier(t, "pendant la panne", n)
			n.echec = false
			m.Passage(ctx, s)
			m.Passage(ctx, s)
			verifier(t, "après la panne : une seule fois", n, "panne:X")
		})

		t.Run(nom+"/baisse de prix : une annonce écartée revient quand elle entre dans le budget", func(t *testing.T) {
			st, n := ouvrir(), &fauxNotifieur{}
			defer st.Close()
			s := &fauxSite{nom: "baisse", pages: [][]model.Listing{{annonce("baisse", "P", 150000, hier)}}}
			m := moteur(t, st, n, s)
			m.Passage(ctx, s)
			verifier(t, "à 150 000 €", n)
			s.pages[0][0].Prix = 130000
			m.Passage(ctx, s)
			m.Passage(ctx, s)
			verifier(t, "à 130 000 €", n, "baisse:P")
		})

		t.Run(nom+"/même bien sur deux sites : envoyé une seule fois", func(t *testing.T) {
			st, n := ouvrir(), &fauxNotifieur{}
			defer st.Close()
			a := &fauxSite{nom: "sitea", pages: [][]model.Listing{{annonce("sitea", "1", 99000, hier)}}}
			b := &fauxSite{nom: "siteb", pages: [][]model.Listing{{annonce("siteb", "9", 99000, hier)}}}
			m := moteur(t, st, n, a, b)
			m.Passage(ctx, a)
			m.Passage(ctx, b)
			verifier(t, "doublon inter-sites", n, "sitea:1")
		})

		for _, fin := range []string{"", "boucle", "404"} {
			t.Run(nom+"/toutes les pages sont lues, la fin de liste est reconnue ("+fin+")", func(t *testing.T) {
				st, n := ouvrir(), &fauxNotifieur{}
				defer st.Close()
				s := &fauxSite{nom: "pages" + fin, fin: fin, pages: [][]model.Listing{
					{annonce("pages"+fin, "1", 100000, hier)}, {annonce("pages"+fin, "22", 100000, hier)}, {annonce("pages"+fin, "333", 100000, hier)}}}
				m := moteur(t, st, n, s)
				for passage := 1; passage <= 2; passage++ {
					s.appels = nil
					b := m.Passage(ctx, s)
					attendues := 3
					if fin != "" {
						attendues = 4 // les 3 pages + celle qui révèle la fin
					}
					if len(s.appels) != attendues || b.Erreurs != 0 || b.Lues != 3 {
						t.Errorf("passage %d : pages demandées %v, lues %d, erreurs %d", passage, s.appels, b.Lues, b.Erreurs)
					}
				}
				verifier(t, "3 pages, 3 annonces, une seule fois chacune", n, "pages"+fin+":1", "pages"+fin+":22", "pages"+fin+":333")
			})
		}

		t.Run(nom+"/site trié par date : arrêt dès qu'une page est entièrement connue", func(t *testing.T) {
			st, n := ouvrir(), &fauxNotifieur{}
			defer st.Close()
			s := &fauxSite{nom: "trie", infos: sites.Infos{TriParDate: true}, pages: [][]model.Listing{
				{annonce("trie", "1", 100000, sansDate)}, {annonce("trie", "2", 100000, sansDate)}, {annonce("trie", "3", 100000, sansDate)}}}
			m := moteur(t, st, n, s)
			m.Passage(ctx, s) // amorçage : les 3 pages sont lues
			if len(s.appels) != 3 {
				t.Fatalf("amorçage : pages lues %v, attendu 3 pages", s.appels)
			}
			s.appels = nil
			m.Passage(ctx, s)
			if len(s.appels) != 1 {
				t.Errorf("après amorçage : pages lues %v, attendu la page 1 seulement", s.appels)
			}
			s.appels = nil
			s.pages[0] = []model.Listing{annonce("trie", "0", 100000, sansDate)} // une nouveauté en tête
			s.pages[1] = []model.Listing{annonce("trie", "1", 100000, sansDate)}
			m.Passage(ctx, s)
			if len(s.appels) != 2 {
				t.Errorf("avec une nouveauté : pages lues %v, attendu pages 1 et 2", s.appels)
			}
			verifier(t, "nouveauté envoyée", n, "trie:0")
		})
	}
}

func TestTester(t *testing.T) {
	hier := time.Now().Add(-24 * time.Hour)
	n := &fauxNotifieur{}
	s := &fauxSite{nom: "essai", fin: "boucle", pages: [][]model.Listing{
		{annonce("essai", "A", 100000, hier), annonce("essai", "CHER", 200000, hier)},
		{annonce("essai", "B", 120000, time.Time{}), annonce("essai", "VIEUX", 90000, time.Now().Add(-30*24*time.Hour))},
	}}
	m := moteur(t, store.NouvelleMemoire(), n, s)
	r := m.Tester(context.Background(), s)
	if r.Recherches != 1 || r.Pages != 2 || r.Lues != 4 || r.Retenues != 3 || r.Recentes != 1 || r.SansDate != 1 || r.NbErreurs != 0 {
		t.Errorf("rapport inattendu : %+v", r)
	}
	if r.Motifs["prix N € hors budget"] != 1 {
		t.Errorf("motifs : %v", r.Motifs)
	}
	verifier(t, "le test n'envoie rien", n)
}
