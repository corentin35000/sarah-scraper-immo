package sites

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"

	"immo-scraper/internal/fetch"
	"immo-scraper/internal/geo"
	"immo-scraper/internal/model"
)

// Orpi — https://www.orpi.com
//
// Page : /recherche?transaction=buy&realEstateTypes[0]=maison&locations[0][value]=calvados&maxPrice=...
// Le HTML contient <div data-component="estate-result" data-result="{...JSON...}"> avec TOUS les
// résultats de la recherche (pas de pagination). L'identifiant est le champ "id" de chaque
// élément de "items" ; l'URL publique est /annonce-vente-{slug}/.
type Orpi struct{}

func (Orpi) Nom() string   { return "orpi" }
func (Orpi) Label() string { return "Orpi" }
func (Orpi) Infos() Infos  { return Infos{} }

func (Orpi) Recherches(d []geo.Departement, _ []string) []Recherche { return parDept(d) }

func (Orpi) url(r Recherche, q Requete) string {
	v := url.Values{}
	v.Set("transaction", "buy")
	v.Set("realEstateTypes[0]", "maison")
	v.Set("realEstateTypes[1]", "appartement")
	v.Set("locations[0][value]", r.Dept.Slug())
	v.Set("locations[0][label]", r.Dept.Nom)
	if q.PrixMax > 0 {
		v.Set("maxPrice", fmt.Sprint(q.PrixMax))
	}
	if q.SurfaceMin > 0 {
		v.Set("minSurface", fmt.Sprint(q.SurfaceMin))
	}
	v.Set("sort", "date-down")
	v.Set("layoutType", "list")
	return "https://www.orpi.com/recherche?" + v.Encode()
}

func (s Orpi) Page(ctx context.Context, c *fetch.Client, r Recherche, q Requete, _ int) (Page, error) {
	body, err := c.Get(ctx, s.url(r, q))
	if err != nil {
		return Page{}, err
	}
	return s.extraire(body)
}

var reOrpiCP = regexp.MustCompile(`-(\d{5})-`)

func (s Orpi) extraire(body []byte) (Page, error) {
	doc, err := html(body)
	if err != nil {
		return Page{}, err
	}
	brut, ok := doc.Find("[data-result]").First().Attr("data-result")
	if !ok {
		return Page{}, erreurStructure(s.Nom(), "attribut data-result absent")
	}
	var res struct {
		Items []struct {
			ID   json.Number `json:"id"`
			Slug string      `json:"slug"`
			Type string      `json:"type"`
			City struct {
				ID   json.Number `json:"id"`
				Name string      `json:"name"`
			} `json:"city"`
			Department struct {
				ID json.Number `json:"id"`
			} `json:"department"`
			Latitude      float64  `json:"latitude"`
			Longitude     float64  `json:"longitude"`
			LongAd        string   `json:"longAd"`
			NbRooms       int      `json:"nbRooms"`
			OnMarketSince string   `json:"onMarketSince"`
			Price         float64  `json:"price"`
			Surface       float64  `json:"surface"`
			Tags          []string `json:"tags"`
			Images        []string `json:"images"`
			Sold          bool     `json:"sold"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(brut), &res); err != nil {
		return Page{}, fmt.Errorf("orpi : JSON data-result illisible : %w", err)
	}
	var p Page
	for _, it := range res.Items {
		if it.ID.String() == "" || it.Slug == "" || it.Sold {
			continue
		}
		l := model.Nouveau(s.Nom(), s.Label())
		l.ID = it.ID.String()
		l.URL = "https://www.orpi.com/annonce-vente-" + it.Slug + "/"
		l.Type = model.TypeDepuisTexte(it.Type)
		l.Ville = it.City.Name
		if m := reOrpiCP.FindStringSubmatch(it.Slug); m != nil {
			l.CodePostal = m[1]
		}
		l.Dept = fmt.Sprintf("%02s", it.Department.ID.String())
		l.Lat, l.Lon = it.Latitude, it.Longitude
		l.Prix = int(it.Price)
		l.Surface = it.Surface
		l.Pieces = it.NbRooms
		l.Description = model.Propre(it.LongAd)
		l.PublieLe = date(it.OnMarketSince)
		if len(it.Images) > 0 {
			l.Image = it.Images[0]
		}
		l.Titre = fmt.Sprintf("%s %d pièces %s", it.Type, it.NbRooms, it.City.Name)
		for _, t := range it.Tags { // "3 chambres", "Jardin", "Terrasse", "Etage : 2"...
			l.CompleterDepuisTexte(t)
		}
		p.Annonces = append(p.Annonces, l)
	}
	return p, nil
}
