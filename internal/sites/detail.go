package sites

import (
	"context"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"immo-scraper/internal/fetch"
	"immo-scraper/internal/model"
)

// Detailleur : sites dont la liste de résultats est pauvre (pas de chambres, pas de DPE...).
// La page de l'annonce n'est téléchargée que pour une annonce NOUVELLE qui passe déjà les
// filtres principaux : cela ne représente que quelques requêtes par jour.
type Detailleur interface {
	Detail(ctx context.Context, c *fetch.Client, l *model.Listing) error
}

var reExcessive = regexp.MustCompile(`(?i)consommation\s+[ée]nerg[ée]tique\s+excessive`)

func metaDescription(doc *goquery.Document) string {
	for _, sel := range []string{`meta[property="og:description"]`, `meta[name="description"]`} {
		if v := model.Propre(doc.Find(sel).First().AttrOr("content", "")); v != "" {
			return v
		}
	}
	return ""
}

// Detail Century 21 : la fiche liste les pièces (<li>Chambre (16,3 m2)</li>), la surface du
// terrain, et une phrase « DPE : classe énergie E (294 kWh/m²/an) ».
func (s Century21) Detail(ctx context.Context, c *fetch.Client, l *model.Listing) error {
	body, err := c.Get(ctx, l.URL)
	if err != nil {
		return err
	}
	return s.extraireDetail(body, l)
}

var (
	reC21Chambre = regexp.MustCompile(`(?i)^chambre\b`)
	reC21Terrain = regexp.MustCompile(`(?i)^surface terrain\s*:\s*[1-9]`)
)

func (Century21) extraireDetail(body []byte, l *model.Listing) error {
	doc, err := html(body)
	if err != nil {
		return err
	}
	chambres := 0
	doc.Find("li").Each(func(_ int, li *goquery.Selection) {
		t := texte(li)
		if reC21Chambre.MatchString(t) {
			chambres++
		}
		if l.Type == model.Maison && reC21Terrain.MatchString(t) && l.Jardin == model.Inconnu {
			l.Jardin = model.Oui
		}
	})
	if l.Chambres < 0 && chambres > 0 {
		l.Chambres = chambres
	}
	if d := metaDescription(doc); len(d) > len(l.Description) {
		l.Description = d
	}
	// La phrase DPE est propre à la fiche : on peut la chercher dans tout le texte de la page.
	l.CompleterDepuisTexte(l.Description, texte(doc.Find("body")))
	return nil
}

// Detail Laforêt : description dans <section id="section-description"> ; le DPE est une image,
// mais la mention légale « consommation énergétique excessive » signale un classement F ou G.
func (s Laforet) Detail(ctx context.Context, c *fetch.Client, l *model.Listing) error {
	body, err := c.Get(ctx, l.URL)
	if err != nil {
		return err
	}
	return s.extraireDetail(body, l)
}

func (Laforet) extraireDetail(body []byte, l *model.Listing) error {
	doc, err := html(body)
	if err != nil {
		return err
	}
	d := strings.TrimSpace(strings.TrimPrefix(texte(doc.Find("#section-description").First()), "Description"))
	if d == "" {
		d = metaDescription(doc)
	}
	if len(d) > len(l.Description) {
		l.Description = d
	}
	l.CompleterDepuisTexte(l.Description)
	if l.DPE == "" && reExcessive.MatchString(texte(doc.Find("#section-energy").First())) {
		l.DPE = "F" // F ou G : la fiche ne donne pas la lettre exacte en texte
	}
	return nil
}
