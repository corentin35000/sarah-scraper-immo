package sites

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"immo-scraper/internal/fetch"
	"immo-scraper/internal/geo"
	"immo-scraper/internal/model"
)

// Century21 — https://www.century21.fr
//
// Pages : /annonces/achat-maison/d-14_calvados/ puis /page-2/, /page-3/...
// (les pages filtrées /annonces/f/... sont interdites par robots.txt : on lit donc les listes
// par département et on filtre nous-mêmes).
// Une annonce = <div data-uid="12595328454"> ; l'identifiant est ce data-uid, qu'on retrouve
// dans l'URL /trouver_logement/detail/12595328454/.
type Century21 struct{}

func (Century21) Nom() string   { return "century21" }
func (Century21) Label() string { return "Century 21" }
func (Century21) Infos() Infos  { return Infos{} }

func (Century21) Recherches(d []geo.Departement, types []string) []Recherche {
	return parDeptEtType(d, types)
}

func (Century21) url(r Recherche, page int) string {
	u := fmt.Sprintf("https://www.century21.fr/annonces/achat-%s/d-%s_%s/", r.Type, strings.ToLower(r.Dept.Code),
		strings.ReplaceAll(r.Dept.Slug(), "-", "_"))
	if page > 1 {
		u += fmt.Sprintf("page-%d/", page)
	}
	return u
}

func (s Century21) Page(ctx context.Context, c *fetch.Client, r Recherche, _ Requete, page int) (Page, error) {
	body, err := c.Get(ctx, s.url(r, page))
	if err != nil {
		return Page{}, err
	}
	return s.extraire(body, r, page)
}

var (
	reC21Lieu = regexp.MustCompile(`^(.*?)\s+(\d{2,3}|2[AB])$`)
	reBr      = regexp.MustCompile(`(?i)<br\s*/?>`)
)

func (s Century21) extraire(body []byte, r Recherche, page int) (Page, error) {
	doc, err := html(body)
	if err != nil {
		return Page{}, err
	}
	var p Page
	doc.Find("[data-uid]").Each(func(_ int, card *goquery.Selection) {
		lien, _ := card.Find(`a[href*="/trouver_logement/detail/"]`).First().Attr("href")
		id, _ := card.Attr("data-uid")
		if id == "" || lien == "" {
			return
		}
		l := model.Nouveau(s.Nom(), s.Label())
		l.ID = id
		l.URL = absolue("https://www.century21.fr", lien)
		l.Dept = r.Dept.Code

		// Bloc titre : "LA ROQUE BAIGNARD 14 <br> 122,50 m2, 5 pièces <div>Ref : 1696</div>"
		bloc, _ := card.Find("h3 .c-text-theme-heading-4").First().Html()
		for i, morceau := range reBr.Split(bloc, -1) {
			frag, err := goquery.NewDocumentFromReader(strings.NewReader(morceau))
			if err != nil {
				continue
			}
			t := texte(frag.Selection)
			if i == 0 {
				if m := reC21Lieu.FindStringSubmatch(t); m != nil {
					l.Ville, l.Dept = m[1], m[2]
				} else {
					l.Ville = t
				}
			} else {
				l.CompleterDepuisTexte(t)
			}
		}
		libelle := texte(card.Find("h3 .c-text-theme-heading-3").First()) // "Maison à vendre"
		l.Type = model.TypeDepuisTexte(libelle)
		if l.Type == "" {
			l.Type = r.Type
		}
		l.Prix = model.Entier(texte(card.Find("h3 .c-text-theme-heading-1").First()))
		l.Description = texte(card.Find(".c-text-theme-base").First())
		if src, ok := card.Find("img").First().Attr("src"); ok {
			l.Image = absolue("https://www.century21.fr", src)
		}
		l.Titre = strings.TrimSpace(fmt.Sprintf("%s %s", libelle, l.Ville))
		l.CompleterDepuisTexte(l.Description)
		p.Annonces = append(p.Annonces, l)
	})
	p.Suivante = doc.Find(fmt.Sprintf(`a[href*="/page-%d/"]`, page+1)).Length() > 0
	return p, nil
}
