package sites

import (
	"context"
	"fmt"

	"github.com/PuerkitoBio/goquery"

	"immo-scraper/internal/fetch"
	"immo-scraper/internal/geo"
	"immo-scraper/internal/model"
)

// Laforet — https://www.laforet.com
//
// Pages : /departement/achat-maison-calvados?page=2 (la recherche /acheter/rechercher?... est
// interdite par robots.txt). 40 annonces par page, toutes les pages sont lues.
// Une annonce = <article data-counter-id-value="53023952"> ; toutes les données sont dans les
// attributs data-gtm-item-*-param du bouton « favoris ». L'identifiant termine aussi l'URL.
type Laforet struct{}

func (Laforet) Nom() string   { return "laforet" }
func (Laforet) Label() string { return "Laforêt" }
func (Laforet) Infos() Infos  { return Infos{} }

func (Laforet) Recherches(d []geo.Departement, types []string) []Recherche {
	return parDeptEtType(d, types)
}

func (s Laforet) Page(ctx context.Context, c *fetch.Client, r Recherche, _ Requete, page int) (Page, error) {
	u := fmt.Sprintf("https://www.laforet.com/departement/achat-%s-%s", r.Type, r.Dept.Slug())
	if page > 1 {
		u += fmt.Sprintf("?page=%d", page)
	}
	body, err := c.Get(ctx, u)
	if err != nil {
		return Page{}, err
	}
	return s.extraire(body, r, page)
}

func (s Laforet) extraire(body []byte, r Recherche, page int) (Page, error) {
	doc, err := html(body)
	if err != nil {
		return Page{}, err
	}
	var p Page
	doc.Find("article[data-counter-id-value]").Each(func(_ int, a *goquery.Selection) {
		b := a.Find("[data-gtm-item-id-param]").First()
		attr := func(nom string) string { return b.AttrOr("data-gtm-item-"+nom+"-param", "") }
		l := model.Nouveau(s.Nom(), s.Label())
		l.ID = a.AttrOr("data-counter-id-value", "")
		lien := a.Find(`a[href*="/acheter/"]`).First().AttrOr("href", "")
		if l.ID == "" || lien == "" {
			return
		}
		l.URL = absolue("https://www.laforet.com", lien)
		l.Type = model.TypeDepuisTexte(attr("type"))
		if l.Type == "" {
			l.Type = r.Type
		}
		l.Ville, l.CodePostal = attr("city"), attr("zipcode")
		l.Dept = geo.DeptDeCP(l.CodePostal)
		l.Prix = model.Entier(attr("price"))
		l.Surface = model.Decimal(attr("size"))
		l.Pieces = model.Entier(attr("rooms-nb"))
		l.Titre = attr("name")
		l.CompleterDepuisTexte(attr("criteria")) // "96 m², 5 pièces, 3 chambres"
		if src := a.Find(`img[src*="/catalog/"]`).First().AttrOr("src", ""); src != "" {
			l.Image = absolue("https://www.laforet.com", src)
		}
		p.Annonces = append(p.Annonces, l)
	})
	p.Suivante = doc.Find(fmt.Sprintf(`a[href*="page=%d"]`, page+1)).Length() > 0
	return p, nil
}
