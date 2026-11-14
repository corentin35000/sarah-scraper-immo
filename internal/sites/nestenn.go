package sites

import (
	"context"
	"fmt"
	"net/url"
	"regexp"

	"immo-scraper/internal/fetch"
	"immo-scraper/internal/geo"
)

// Nestenn — https://nestenn.com
//
// La recherche ne se fait qu'autour d'un code postal :
// /listing?typeTransaction=acheter&villes[]=14000&rayon=20&prix_max=...&page=2
// Pour chaque zone, on interroge donc une série de codes postaux dont les cercles la couvrent. Fiche : /appartement-2-pieces-...-ref-39677382 (l'identifiant
// est le nombre après « -ref- »). Carte : "14000 CAEN | Appartement à vendre | 56m² | 2 pièces | 1 chambre | 162 000 €".
type Nestenn struct{}

var nestennCartes = Generique{nom: "nestenn", label: "Nestenn", base: "https://nestenn.com", depts: []string{"*"},
	lien:  regexp.MustCompile(`^/?(?P<type>[a-z]+)-.*-ref-(?P<id>\d+)$`),
	ville: regexp.MustCompile(`(?:^|\| )(?P<cp>\d{5}) (?P<ville>[^|]+?) \|`)}

func (Nestenn) Nom() string   { return "nestenn" }
func (Nestenn) Label() string { return "Nestenn" }
func (Nestenn) Infos() Infos  { return Infos{} }

func (Nestenn) Recherches([]geo.Departement, []string) []Recherche { return nil }

func (Nestenn) RecherchesZones(zones []geo.Zone) []Recherche {
	var out []Recherche
	vus := map[string]bool{}
	ajouter := func(cp string, rayon int) {
		cle := fmt.Sprintf("%s|%d", cp, rayon)
		if cp != "" && !vus[cle] {
			vus[cle] = true
			out = append(out, Recherche{Cle: cle, CP: cp, Rayon: rayon})
		}
	}
	for _, z := range zones {
		// Un point tous les 10 km, recherche à 20 km autour de chacun : large recouvrement,
		// que la zone soit un département entier ou un cercle.
		for _, cp := range geo.CouvertureZone(z, 10) {
			ajouter(cp, 20)
		}
	}
	return out
}

func (Nestenn) url(r Recherche, q Requete, page int) string {
	v := url.Values{}
	v.Set("sort", "")
	v.Set("typeTransaction", "acheter")
	v.Set("villes[]", r.CP)
	v.Set("rayon", fmt.Sprint(r.Rayon))
	if q.PrixMax > 0 {
		v.Set("prix_max", fmt.Sprint(q.PrixMax))
	}
	if page > 1 {
		v.Set("page", fmt.Sprint(page))
	}
	return "https://nestenn.com/listing?" + v.Encode()
}

func (s Nestenn) Page(ctx context.Context, c *fetch.Client, r Recherche, q Requete, page int) (Page, error) {
	body, err := c.Get(ctx, s.url(r, q, page))
	if err != nil {
		return Page{}, err
	}
	return nestennCartes.extraire(body, r)
}
