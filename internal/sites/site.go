// Package sites contient un scraper par site. Chaque scraper sait :
//   - construire ses recherches (une par département, parfois par type de bien),
//   - télécharger une page de résultats,
//   - en extraire des annonces normalisées, avec l'identifiant propre au site.
package sites

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"

	"immo-scraper/internal/fetch"
	"immo-scraper/internal/geo"
	"immo-scraper/internal/model"
)

// Requete : critères que certains sites savent appliquer eux-mêmes (ce qui réduit le nombre
// de pages à lire). Tous les filtres sont de toute façon ré-appliqués localement ensuite.
type Requete struct {
	PrixMax    int
	SurfaceMin int
	PiecesMin  int
}

// Recherche : une « liste de résultats » à parcourir sur un site.
type Recherche struct {
	Cle  string // identifiant stable de la recherche, ex. "14|maison"
	Dept geo.Departement
	Type string // "maison", "appartement" ou "" quand la recherche couvre les deux
	// CP et Rayon : pour les sites qui cherchent autour d'un code postal (voir ParZones).
	CP    string
	Rayon int
}

// ParZones : sites dont la recherche se fait autour d'un code postal et non par département.
// Quand un site l'implémente, ses recherches sont construites à partir des zones.
type ParZones interface {
	RecherchesZones(zones []geo.Zone) []Recherche
}

// Page : annonces d'une page de résultats + présence d'une page suivante.
type Page struct {
	Annonces []model.Listing
	Suivante bool
}

// Infos décrit le comportement du site.
type Infos struct {
	// TriParDate : le site trie explicitement par date de publication décroissante ET donne
	// cette date. On s'arrête alors dès qu'une page ne contient plus que des annonces déjà
	// connues ou plus vieilles que age_max_jours ; partout ailleurs, toutes les pages sont lues.
	TriParDate bool
	// PauseMin : délai minimal entre deux requêtes (Crawl-delay du robots.txt le cas échéant).
	PauseMin time.Duration
	// IntervalleMin : cadence par défaut des sites « lourds » (pages volumineuses ou listes à
	// parcourir en entier faute de filtre côté site) ; 0 = cadence globale (60 s).
	// Se règle site par site dans config.yaml (sites.<nom>.intervalle).
	IntervalleMin time.Duration
}

type Site interface {
	Nom() string   // identifiant technique, utilisé dans config.yaml et en base
	Label() string // nom lisible
	Infos() Infos
	Recherches(depts []geo.Departement, types []string) []Recherche
	Page(ctx context.Context, c *fetch.Client, r Recherche, q Requete, page int) (Page, error)
}

// Tous renvoie la liste des sites pris en charge.
func Tous() []Site {
	return append([]Site{
		Bienici{}, Century21{}, Fnaim{}, Laforet{}, Notaires{}, Orpi{}, SquareHabitat{},
	}, append(Agences(), Nestenn{}, Bienveo{})...)
}

// --- outils communs ---

func parDept(depts []geo.Departement) []Recherche {
	var out []Recherche
	for _, d := range depts {
		out = append(out, Recherche{Cle: d.Code, Dept: d})
	}
	return out
}

func parDeptEtType(depts []geo.Departement, types []string) []Recherche {
	var out []Recherche
	for _, d := range depts {
		for _, t := range types {
			out = append(out, Recherche{Cle: d.Code + "|" + t, Dept: d, Type: t})
		}
	}
	return out
}

func absolue(base, href string) string {
	if href == "" {
		return ""
	}
	b, err := url.Parse(base)
	if err != nil {
		return href
	}
	u, err := b.Parse(strings.TrimSpace(href))
	if err != nil {
		return href
	}
	return u.String()
}

func html(body []byte) (*goquery.Document, error) {
	return goquery.NewDocumentFromReader(bytes.NewReader(body))
}

func texte(s *goquery.Selection) string { return model.Propre(s.Text()) }

// nombre lit un champ JSON qui peut être un nombre, une chaîne ("347 000") ou absent.
func nombre(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case json.Number:
		f, _ := x.Float64()
		return f
	case string:
		return model.Decimal(x)
	case bool:
		if x {
			return 1
		}
	}
	return 0
}

func chaine(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case json.Number:
		return x.String()
	}
	return ""
}

// date accepte les formats rencontrés sur les différents sites.
func date(s string) time.Time {
	for _, f := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(f, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

func erreurStructure(site, quoi string) error {
	return fmt.Errorf("%s : structure de page inattendue (%s) — le site a peut-être changé", site, quoi)
}
