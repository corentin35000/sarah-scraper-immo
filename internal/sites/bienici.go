package sites

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sync"

	"immo-scraper/internal/fetch"
	"immo-scraper/internal/geo"
	"immo-scraper/internal/model"
)

// Bienici — https://www.bienici.com (portail des agences : Orpi, Century 21, Laforêt, iad,
// Guy Hoquet, indépendants... publient ici ; c'est la source la plus large)
//
// Le site interroge /realEstateAds.json?filters={...} (JSON). On trie par date de publication
// décroissante et on laisse le site filtrer prix, surface, pièces et chambres.
// L'identifiant est le champ "id" (ex. "iad-france-2159490") ; l'URL est /annonce/{id}.
// Chaque annonce porte sa date de publication, le DPE, jardin/terrasse et l'étage.
type Bienici struct{}

func (Bienici) Nom() string   { return "bienici" }
func (Bienici) Label() string { return "Bien'ici" }
func (Bienici) Infos() Infos  { return Infos{TriParDate: true} }

func (Bienici) Recherches(d []geo.Departement, _ []string) []Recherche { return parDept(d) }

// Identifiants de zone Bien'ici des départements (relevés sur le site). Les autres
// départements sont résolus à la volée via res.bienici.com/place.json.
var (
	bieniciZones = map[string]string{"14": "-7453", "27": "-7435", "35": "-7465", "50": "-7404", "61": "-7419", "76": "-7426"}
	bieniciMu    sync.Mutex
)

const bieniciParPage = 24

func (Bienici) zone(ctx context.Context, c *fetch.Client, d geo.Departement) (string, error) {
	bieniciMu.Lock()
	z, ok := bieniciZones[d.Code]
	bieniciMu.Unlock()
	if ok {
		return z, nil
	}
	u := "https://res.bienici.com/place.json?q=" + url.QueryEscape(d.Slug()+"-"+d.Code) + "&type=department&prefix=no"
	body, err := c.Get(ctx, u, "Accept", "application/json")
	if err != nil {
		return "", err
	}
	type lieu struct {
		ZoneIds []string `json:"zoneIds"`
	}
	var un lieu
	var plusieurs []lieu
	if json.Unmarshal(body, &plusieurs) == nil && len(plusieurs) > 0 {
		un = plusieurs[0]
	} else if err := json.Unmarshal(body, &un); err != nil {
		return "", erreurStructure("bienici", "place.json")
	}
	if len(un.ZoneIds) == 0 {
		return "", fmt.Errorf("bienici : zone introuvable pour le département %s", d.Code)
	}
	bieniciMu.Lock()
	bieniciZones[d.Code] = un.ZoneIds[0]
	bieniciMu.Unlock()
	return un.ZoneIds[0], nil
}

func (Bienici) url(zone string, q Requete, page int) string {
	f := map[string]any{
		"size": bieniciParPage, "from": (page - 1) * bieniciParPage, "page": page,
		"filterType": "buy", "propertyType": []string{"house", "flat"},
		"sortBy": "publicationDate", "sortOrder": "desc", "onTheMarket": []bool{true},
		"zoneIdsByTypes": map[string]any{"zoneIds": []string{zone}},
	}
	if q.PrixMax > 0 {
		f["maxPrice"] = q.PrixMax
	}
	if q.SurfaceMin > 0 {
		f["minArea"] = q.SurfaceMin
	}
	if q.PiecesMin > 0 {
		f["minRooms"] = q.PiecesMin
	}
	b, _ := json.Marshal(f)
	return "https://www.bienici.com/realEstateAds.json?filters=" + url.QueryEscape(string(b))
}

func (s Bienici) Page(ctx context.Context, c *fetch.Client, r Recherche, q Requete, page int) (Page, error) {
	zone, err := s.zone(ctx, c, r.Dept)
	if err != nil {
		return Page{}, err
	}
	body, err := c.Get(ctx, s.url(zone, q, page), "Accept", "application/json")
	if err != nil {
		return Page{}, err
	}
	return s.extraire(body)
}

func (s Bienici) extraire(body []byte) (Page, error) {
	var res struct {
		Total int `json:"total"`
		From  int `json:"from"`
		Ads   []struct {
			ID              string `json:"id"`
			Title           string `json:"title"`
			PropertyType    string `json:"propertyType"`
			City            string `json:"city"`
			PostalCode      string `json:"postalCode"`
			DepartmentCode  string `json:"departmentCode"`
			Price           any    `json:"price"` // nombre, ou [min, max] pour un programme neuf
			SurfaceArea     any    `json:"surfaceArea"`
			RoomsQuantity   any    `json:"roomsQuantity"`
			BedroomsQty     any    `json:"bedroomsQuantity"`
			Description     string `json:"description"`
			PublicationDate string `json:"publicationDate"`
			Energy          string `json:"energyClassification"`
			HasGarden       *bool  `json:"hasGarden"`
			HasTerrace      *bool  `json:"hasTerrace"`
			Floor           *int   `json:"floor"`
			NewProperty     bool   `json:"newProperty"`
			Photos          []struct {
				URL string `json:"url"`
			} `json:"photos"`
			BlurInfo struct {
				Position struct {
					Lat float64 `json:"lat"`
					Lon float64 `json:"lon"`
				} `json:"position"`
			} `json:"blurInfo"`
			District struct {
				Insee string `json:"insee_code"`
			} `json:"district"`
		} `json:"realEstateAds"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return Page{}, erreurStructure(s.Nom(), "réponse non JSON")
	}
	var p Page
	for _, a := range res.Ads {
		if a.ID == "" {
			continue
		}
		l := model.Nouveau(s.Nom(), s.Label())
		l.ID = a.ID
		l.URL = "https://www.bienici.com/annonce/" + url.PathEscape(a.ID)
		l.Titre = a.Title
		l.Type = model.TypeDepuisTexte(a.PropertyType)
		l.Ville, l.CodePostal, l.Dept, l.Insee = a.City, a.PostalCode, a.DepartmentCode, a.District.Insee
		l.Lat, l.Lon = a.BlurInfo.Position.Lat, a.BlurInfo.Position.Lon
		l.Prix = int(nombre(a.Price))
		l.Surface = nombre(a.SurfaceArea)
		l.Pieces = int(nombre(a.RoomsQuantity))
		if a.BedroomsQty != nil {
			l.Chambres = int(nombre(a.BedroomsQty))
		}
		l.Description = model.Propre(a.Description)
		l.PublieLe = date(a.PublicationDate)
		if len(a.Energy) == 1 && a.Energy >= "A" && a.Energy <= "G" {
			l.DPE = a.Energy
		}
		// Un « false » peut signifier « non renseigné par l'agence » : on ne retient que les « true ».
		if a.HasGarden != nil && *a.HasGarden {
			l.Jardin = model.Oui
		}
		if a.HasTerrace != nil && *a.HasTerrace {
			l.Terrasse = model.Oui
		}
		if a.Floor != nil && l.Type == model.Appartement {
			l.Etage = *a.Floor
		}
		if len(a.Photos) > 0 {
			l.Image = a.Photos[0].URL
		}
		l.CompleterDepuisTexte(l.Description)
		p.Annonces = append(p.Annonces, l)
	}
	p.Suivante = res.From+len(res.Ads) < res.Total && len(res.Ads) > 0
	return p, nil
}
