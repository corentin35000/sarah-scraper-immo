package sites

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"immo-scraper/internal/fetch"
	"immo-scraper/internal/geo"
	"immo-scraper/internal/model"
)

// SquareHabitat — https://www.squarehabitat.fr (agences du Crédit Agricole)
//
// Page : /annonces/achat/bien/maison/immobilier/normandie/calvados-14?page=2
// Le site est une application Angular rendue côté serveur : les données sont dans
// <script id="ng-state" type="application/json">, sous la clé "apiBienUrl/bien" -> "biens".
// L'identifiant est "codeRef" (un UUID), qui termine aussi l'URL de l'annonce.
// Chaque bien porte sa date de création, ses coordonnées et le nombre de chambres.
type SquareHabitat struct{}

func (SquareHabitat) Nom() string   { return "squarehabitat" }
func (SquareHabitat) Label() string { return "Square Habitat" }
func (SquareHabitat) Infos() Infos  { return Infos{} }

func (SquareHabitat) Recherches(d []geo.Departement, types []string) []Recherche {
	return parDeptEtType(d, types)
}

func (s SquareHabitat) Page(ctx context.Context, c *fetch.Client, r Recherche, _ Requete, page int) (Page, error) {
	u := fmt.Sprintf("https://www.squarehabitat.fr/annonces/achat/bien/%s/immobilier/%s/%s-%s",
		r.Type, r.Dept.SlugRegion(), r.Dept.Slug(), strings.ToLower(r.Dept.Code))
	if page > 1 {
		u += fmt.Sprintf("?page=%d", page)
	}
	body, err := c.Get(ctx, u)
	if err != nil {
		return Page{}, err
	}
	return s.extraire(body, r)
}

var reNgState = regexp.MustCompile(`(?s)<script[^>]*id="ng-state"[^>]*>(.*?)</script>`)

func (s SquareHabitat) extraire(body []byte, r Recherche) (Page, error) {
	m := reNgState.FindSubmatch(body)
	if m == nil {
		return Page{}, erreurStructure(s.Nom(), "script ng-state absent")
	}
	var etat map[string]json.RawMessage
	if err := json.Unmarshal(m[1], &etat); err != nil {
		return Page{}, erreurStructure(s.Nom(), "ng-state illisible")
	}
	type bien struct {
		CodeRef          string  `json:"codeRef"`
		CodeCategorie    string  `json:"codeCategorie"`
		CodePostal       string  `json:"codePostal"`
		DateCreation     string  `json:"dateCreation"`
		IsDisponible     bool    `json:"isDisponible"`
		IsProgramme      bool    `json:"isProgramme"`
		Latitude         float64 `json:"latitude"`
		Longitude        float64 `json:"longitude"`
		NbChambres       *int    `json:"nbChambres"`
		NbPieces         int     `json:"nbPieces"`
		Prix             float64 `json:"prix"`
		SlugHolding      string  `json:"slugHolding"`
		SurfaceHabitable float64 `json:"surfaceHabitable"`
		SurfaceJardin    float64 `json:"surfaceJardin"`
		SurfaceTerrain   float64 `json:"surfaceTerrain"`
		SurfaceTerrasse  float64 `json:"surfaceTerrasse"`
		TexteAnnonce     string  `json:"texteAnnonce"`
		TypeBien         string  `json:"typeBien"`
		Ville            string  `json:"ville"`
		Medias           []struct {
			Extension  string `json:"extension"`
			ExternalID string `json:"externalId"`
		} `json:"medias"`
	}
	var res struct {
		Biens      []bien `json:"biens"`
		Pagination struct {
			HasNext bool `json:"hasNext"`
		} `json:"pagination"`
	}
	trouve := false
	for cle, v := range etat {
		if strings.HasPrefix(cle, "apiBienUrl/bien") && json.Unmarshal(v, &res) == nil && res.Biens != nil {
			trouve = true
			break
		}
	}
	if !trouve {
		return Page{}, erreurStructure(s.Nom(), `clé "apiBienUrl/bien" absente de ng-state`)
	}
	var p Page
	for _, b := range res.Biens {
		if b.CodeRef == "" || b.IsProgramme || b.TypeBien == "" {
			continue // programmes neufs : pas un bien unique
		}
		l := model.Nouveau(s.Nom(), s.Label())
		l.ID = b.CodeRef
		categorie := strings.ReplaceAll(strings.ToLower(b.CodeCategorie), "_", "-") // ACHAT_ANCIEN -> achat-ancien
		l.URL = fmt.Sprintf("https://www.squarehabitat.fr/%s/annonces/biens/%s/%s/%s/%s",
			b.SlugHolding, categorie, geo.Slug(b.TypeBien), geo.Slug(b.Ville), b.CodeRef)
		l.Type = model.TypeDepuisTexte(b.TypeBien)
		l.Ville, l.CodePostal = b.Ville, b.CodePostal
		l.Dept = geo.DeptDeCP(b.CodePostal)
		if l.Dept == "" {
			l.Dept = r.Dept.Code
		}
		l.Lat, l.Lon = b.Latitude, b.Longitude
		l.Prix = int(b.Prix)
		l.Surface = b.SurfaceHabitable
		l.Pieces = b.NbPieces
		if b.NbChambres != nil {
			l.Chambres = *b.NbChambres
		}
		l.Description = model.Propre(b.TexteAnnonce)
		l.PublieLe = date(b.DateCreation)
		if b.SurfaceJardin > 0 || (l.Type == model.Maison && b.SurfaceTerrain > 0) {
			l.Jardin = model.Oui
		}
		if b.SurfaceTerrasse > 0 {
			l.Terrasse = model.Oui
		}
		if len(b.Medias) > 0 && b.Medias[0].ExternalID != "" {
			l.Image = fmt.Sprintf("https://www.squarehabitat.fr/medias/biens/m/%s.%s", b.Medias[0].ExternalID, b.Medias[0].Extension)
		}
		l.Titre = fmt.Sprintf("%s %d pièces %s", b.TypeBien, b.NbPieces, b.Ville)
		l.CompleterDepuisTexte(l.Description)
		p.Annonces = append(p.Annonces, l)
	}
	p.Suivante = res.Pagination.HasNext
	return p, nil
}
