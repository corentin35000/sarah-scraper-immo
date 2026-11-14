package sites

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"immo-scraper/internal/fetch"
	"immo-scraper/internal/geo"
	"immo-scraper/internal/model"
)

// Fnaim — https://www.fnaim.fr (annonces des agences adhérentes à la fédération)
//
// Page : /17-acheter.htm?localites=[{"id":"14","type":"2",...}]&TYPE[]=1&TYPE[]=2&PRIX_MAX=...&ip=2
// Le site filtre lui-même par département, type, prix max et nombre de pièces min.
// Une annonce = <li class="item"> contenant <a class="linkAnnonce" data-id="53221723" ...> ;
// l'identifiant est ce data-id, présent aussi dans l'URL /annonce-immobiliere/53221723/...
type Fnaim struct{}

func (Fnaim) Nom() string   { return "fnaim" }
func (Fnaim) Label() string { return "FNAIM" }
func (Fnaim) Infos() Infos  { return Infos{} }

func (Fnaim) Recherches(d []geo.Departement, _ []string) []Recherche { return parDept(d) }

func (Fnaim) url(r Recherche, q Requete, page int) string {
	label := strings.ToUpper(r.Dept.Nom) + " (" + r.Dept.Code + ")"
	loc, _ := json.Marshal([]map[string]string{{"label": label, "value": label, "id": r.Dept.Code, "type": "2"}})
	v := url.Values{}
	v.Set("localites", string(loc))
	v.Add("TYPE[]", "1") // appartements
	v.Add("TYPE[]", "2") // maisons
	if q.PiecesMin > 0 {
		v.Add("NB_PIECES[]", fmt.Sprint(min(q.PiecesMin, 7)))
	}
	if q.PrixMax > 0 {
		v.Set("PRIX_MAX", fmt.Sprint(q.PrixMax))
	}
	v.Set("idtf", "17")
	v.Set("TRANSACTION", "1")
	v.Set("submit", "Rechercher")
	if page > 1 {
		v.Set("ip", fmt.Sprint(page))
	}
	return "https://www.fnaim.fr/17-acheter.htm?" + v.Encode()
}

func (s Fnaim) Page(ctx context.Context, c *fetch.Client, r Recherche, q Requete, page int) (Page, error) {
	body, err := c.Get(ctx, s.url(r, q, page))
	if err != nil {
		return Page{}, err
	}
	return s.extraire(body)
}

// "Maison 10 pièces 270m² ST CONTEST 14280"
var reFnaimTitre = regexp.MustCompile(`^(\S+)\s+(?:(\d+)\s+pi[èe]ces?\s+)?(?:([\d.,]+)\s*m²\s+)?(.*?)\s+(\d{5})$`)

func (s Fnaim) extraire(body []byte) (Page, error) {
	doc, err := html(body)
	if err != nil {
		return Page{}, err
	}
	var p Page
	doc.Find("li.item").Each(func(_ int, li *goquery.Selection) {
		a := li.Find("a.linkAnnonce[data-id]").First()
		l := model.Nouveau(s.Nom(), s.Label())
		l.ID = a.AttrOr("data-id", "")
		lien := a.AttrOr("href", "")
		if l.ID == "" || lien == "" {
			return
		}
		l.URL = absolue("https://www.fnaim.fr", lien)
		l.Titre = model.Propre(a.AttrOr("data-title", ""))
		l.Dept = a.AttrOr("data-iddpt", "")
		switch a.AttrOr("data-type", "") {
		case "1":
			l.Type = model.Appartement
		case "2":
			l.Type = model.Maison
		}
		if m := reFnaimTitre.FindStringSubmatch(l.Titre); m != nil {
			if l.Type == "" {
				l.Type = model.TypeDepuisTexte(m[1])
			}
			l.Pieces = model.Entier(m[2])
			l.Surface = model.Decimal(m[3])
			l.Ville, l.CodePostal = m[4], m[5]
		}
		l.Prix = model.Entier(texte(li.Find("p.price").First())) // 0 si « Nous consulter »
		l.Description = texte(li.Find("p.description").First())
		l.CompleterDepuisTexte(texte(li.Find(".typeChambre").First()))
		if li.Find(".typeJardin").Length() > 0 {
			l.Jardin = model.Oui
		}
		if li.Find(".typeTerrasse").Length() > 0 {
			l.Terrasse = model.Oui
		}
		l.Image = li.Find(".itemImage img").First().AttrOr("src", "")
		l.CompleterDepuisTexte(l.Description)
		p.Annonces = append(p.Annonces, l)
	})
	p.Suivante = doc.Find(".regletteNavigation .next a").Length() > 0
	return p, nil
}
