package sites

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"time"

	"immo-scraper/internal/fetch"
	"immo-scraper/internal/geo"
	"immo-scraper/internal/model"
)

// Notaires — https://www.immobilier.notaires.fr (annonces des offices notariaux)
//
// Le site interroge une API JSON publique :
// /pub-services/inotr-www-annonces/v1/annonces?departements=14&typeBiens=MAI,APP&prixMax=...&page=2
// qui filtre par département, type, prix, surface et pièces. L'identifiant est "annonceId",
// qui termine aussi l'URL de l'annonce. robots.txt demande 10 s entre deux requêtes.
type Notaires struct{}

func (Notaires) Nom() string   { return "notaires" }
func (Notaires) Label() string { return "Immobilier.notaires.fr" }
func (Notaires) Infos() Infos  { return Infos{PauseMin: 10 * time.Second} }

func (Notaires) Recherches(d []geo.Departement, _ []string) []Recherche { return parDept(d) }

const notairesParPage = 30

func (Notaires) url(r Recherche, q Requete, page int) string {
	v := url.Values{}
	v.Set("offset", fmt.Sprint((page-1)*notairesParPage))
	v.Set("page", fmt.Sprint(page))
	v.Set("parPage", fmt.Sprint(notairesParPage))
	v.Set("perimetre", "0")
	v.Set("departements", r.Dept.Code)
	v.Set("typeBiens", "MAI,APP")
	v.Set("typeTransactions", "VENTE")
	if q.PrixMax > 0 {
		v.Set("prixMax", fmt.Sprint(q.PrixMax))
	}
	if q.SurfaceMin > 0 {
		v.Set("surfaceMin", fmt.Sprint(q.SurfaceMin))
	}
	if q.PiecesMin > 0 {
		v.Set("nbPiecesMin", fmt.Sprint(q.PiecesMin))
	}
	return "https://www.immobilier.notaires.fr/pub-services/inotr-www-annonces/v1/annonces?" + v.Encode()
}

func (s Notaires) Page(ctx context.Context, c *fetch.Client, r Recherche, q Requete, page int) (Page, error) {
	body, err := c.Get(ctx, s.url(r, q, page), "Accept", "application/json")
	if err != nil {
		return Page{}, err
	}
	return s.extraire(body)
}

func (s Notaires) extraire(body []byte) (Page, error) {
	var res struct {
		NbPages  int `json:"nbPages"`
		Page     int `json:"page"`
		Annonces []struct {
			AnnonceID    json.Number `json:"annonceId"`
			TypeBien     string      `json:"typeBien"`
			CodePostal   string      `json:"codePostal"`
			CommuneNom   string      `json:"communeNom"`
			LocaliteNom  string      `json:"localiteNom"`
			InseeCommune string      `json:"inseeCommune"`
			InseeDept    string      `json:"inseeDepartement"`
			DateCreation string      `json:"dateCreation"`
			Description  string      `json:"descriptionFr"`
			NbChambres   *int        `json:"nbChambres"`
			NbPieces     int         `json:"nbPieces"`
			PrixAffiche  float64     `json:"prixAffiche"`
			Surface      float64     `json:"surface"`
			SurfaceTerr  float64     `json:"surfaceTerrain"`
			URL          string      `json:"urlDetailAnnonceFr"`
			Photo        string      `json:"urlPhotoPrincipale"`
			Viager       string      `json:"viager"`
			TypeTransac  string      `json:"typeTransaction"`
			BienVendu    string      `json:"bienVendu"`
			ModeVente    string      `json:"modeVente"`
		} `json:"annonceResumeDto"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return Page{}, erreurStructure(s.Nom(), "réponse non JSON")
	}
	var p Page
	for _, a := range res.Annonces {
		if a.AnnonceID.String() == "" || a.URL == "" || a.Viager == "OUI" || a.BienVendu == "OUI" {
			continue
		}
		l := model.Nouveau(s.Nom(), s.Label())
		l.ID = a.AnnonceID.String()
		l.URL = a.URL
		switch a.TypeBien {
		case "MAI":
			l.Type = model.Maison
		case "APP":
			l.Type = model.Appartement
		}
		l.Ville = a.LocaliteNom
		if l.Ville == "" {
			l.Ville = a.CommuneNom
		}
		l.CodePostal, l.Insee, l.Dept = a.CodePostal, a.InseeCommune, a.InseeDept
		l.Prix = int(a.PrixAffiche)
		l.Surface = a.Surface
		l.Pieces = a.NbPieces
		if a.NbChambres != nil {
			l.Chambres = *a.NbChambres
		}
		l.Description = model.Propre(a.Description)
		l.PublieLe = date(a.DateCreation)
		l.Image = a.Photo
		if l.Type == model.Maison && a.SurfaceTerr > 0 {
			l.Jardin = model.Oui
		}
		l.Titre = fmt.Sprintf("%s %d pièces %s", l.Type, l.Pieces, l.Ville)
		l.CompleterDepuisTexte(l.Description)
		p.Annonces = append(p.Annonces, l)
	}
	p.Suivante = res.Page < res.NbPages
	return p, nil
}
