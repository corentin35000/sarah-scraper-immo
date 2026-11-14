package sites

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
	xhtml "golang.org/x/net/html"

	"immo-scraper/internal/fetch"
	"immo-scraper/internal/geo"
	"immo-scraper/internal/model"
)

// Generique : scraper commun aux sites d'agences « classiques » (une liste paginée de cartes,
// chaque carte pointant vers la fiche du bien). Une agence se décrit en quelques lignes dans
// agences.go : l'adresse des pages de liste et l'expression qui reconnaît un lien d'annonce.
//
// Fonctionnement : on repère tous les liens d'annonce de la page ; la « carte » d'une annonce
// est le plus grand bloc HTML qui ne contient que ce lien-là ; type, prix, surface, pièces,
// chambres, ville et code postal sont lus dans l'URL de la fiche puis dans le texte de la carte.
type Generique struct {
	nom, label, base string
	// depts : départements couverts par l'agence. Sert à situer une ville donnée sans code
	// postal ; le site n'est pas interrogé si aucun n'est dans les zones de config.yaml.
	depts []string
	// listes : pages de liste d'une agence régionale (%d = numéro de page). Si parDept est
	// renseigné à la place, une recherche est faite par département et par type de bien.
	listes  []listeGen
	parDept func(d geo.Departement, typ string, page int, q Requete) string
	// lien : reconnaît le chemin d'une fiche. Groupes nommés : id (obligatoire), type, ville,
	// cp (5 chiffres) ou dept (2 chiffres), insee, pieces.
	lien *regexp.Regexp
	// ville / chambres : expressions facultatives appliquées au texte de la carte, dont les
	// morceaux sont séparés par " | ". « ville » utilise les groupes nommés ville et cp.
	ville, chambres *regexp.Regexp
}

type listeGen struct {
	cle, typ string
	// chemin de la page 1 et modèle des pages suivantes (%d). suite == "" : liste sans pagination.
	premiere, suite string
}

func (g Generique) Nom() string   { return g.nom }
func (g Generique) Label() string { return g.label }
func (g Generique) Infos() Infos  { return Infos{} }

func (g Generique) Recherches(depts []geo.Departement, types []string) []Recherche {
	var out []Recherche
	for _, d := range depts {
		for _, code := range g.depts {
			if d.Code != code && code != "*" {
				continue
			}
			if g.parDept != nil {
				for _, t := range types {
					out = append(out, Recherche{Cle: d.Code + "|" + t, Dept: d, Type: t})
				}
			} else if len(out) == 0 {
				for _, l := range g.listes {
					out = append(out, Recherche{Cle: l.cle, Type: l.typ})
				}
			}
		}
	}
	return out
}

func (g Generique) adresse(r Recherche, page int, q Requete) string {
	if g.parDept != nil {
		if chemin := g.parDept(r.Dept, r.Type, page, q); chemin != "" {
			return g.base + chemin
		}
		return ""
	}
	for _, l := range g.listes {
		if l.cle == r.Cle {
			if page == 1 {
				return g.base + l.premiere
			}
			if l.suite == "" {
				return ""
			}
			return g.base + fmt.Sprintf(l.suite, page)
		}
	}
	return ""
}

func (g Generique) Page(ctx context.Context, c *fetch.Client, r Recherche, q Requete, page int) (Page, error) {
	u := g.adresse(r, page, q)
	if u == "" {
		return Page{}, nil // liste sans pagination : une seule page
	}
	body, err := c.Get(ctx, u)
	if err != nil {
		return Page{}, err
	}
	return g.extraire(body, r)
}

func (g Generique) groupes(href string) map[string]string {
	u, err := url.Parse(strings.TrimSpace(href))
	if err != nil {
		return nil
	}
	m := g.lien.FindStringSubmatch(u.Path)
	if m == nil {
		return nil
	}
	out := map[string]string{}
	for i, nom := range g.lien.SubexpNames() {
		if nom != "" {
			out[nom] = m[i]
		}
	}
	return out
}

var (
	reTn        = regexp.MustCompile(`(?i)\b[TF]\s?(\d)\b`)
	reCPParen   = regexp.MustCompile(`\(\s*(\d{5})\s*\)`)
	reMontant   = regexp.MustCompile(`(\d[\d\s\x{00a0}\x{202f}.]*)(,\d{1,2})?\s*(?:€|(?i:euros?|eur)\b)`)
	reDevise    = regexp.MustCompile(`€|(?i)\beur(?:os?)?\b`)
	rePrixM2    = regexp.MustCompile(`(\d[\d\s\x{00a0}\x{202f}]*)\s*€\s*/\s*m`)
	rePasLePrix = regexp.MustCompile(`(?i)/\s*m|par mois|/ ?mois|mensu`)
)

// morceauxTexte renvoie les textes d'un bloc HTML, un par nœud texte (hors scripts et styles).
func morceauxTexte(s *goquery.Selection) []string {
	var out []string
	var visiter func(n *xhtml.Node)
	visiter = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode && (n.Data == "script" || n.Data == "style" || n.Data == "noscript") {
			return
		}
		if n.Type == xhtml.TextNode {
			if t := model.Propre(n.Data); t != "" {
				out = append(out, t)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visiter(c)
		}
	}
	for _, n := range s.Nodes {
		visiter(n)
	}
	return out
}

// prixCarte : le plus grand montant en euros de la carte, en ignorant les prix au m²,
// les mensualités et les montants à virgule.
func prixCarte(morceaux []string) int {
	meilleur := 0
	for i, m := range morceaux {
		if !reDevise.MatchString(m) {
			continue
		}
		t := m
		if model.Entier(m) == 0 && i > 0 { // "185 000" et "€" dans deux éléments voisins
			t = morceaux[i-1] + " " + m
		}
		suite := ""
		if i+1 < len(morceaux) {
			suite = morceaux[i+1]
		}
		for _, x := range reMontant.FindAllStringSubmatchIndex(t, -1) {
			apres := t[x[1]:] + " " + suite
			if len(apres) > 25 {
				apres = apres[:25]
			}
			if i := strings.IndexAny(apres, "0123456789"); i >= 0 {
				apres = apres[:i] // ne pas lire le montant suivant : "290 000 € | (2 736 €/m²)"
			}
			if x[4] >= 0 || rePasLePrix.MatchString(apres) { // décimales, ou « € / m² », « € par mois »
				continue
			}
			if v := model.Entier(t[x[2]:x[3]]); v > meilleur && v >= 1000 {
				meilleur = v
			}
		}
	}
	return meilleur
}

func nomDepuisSlug(s string) string {
	mots := strings.Split(strings.ReplaceAll(s, "-", " "), " ")
	for i, m := range mots {
		if len(m) > 2 || i == 0 {
			mots[i] = strings.ToUpper(m[:1]) + m[1:]
		}
	}
	return strings.Join(mots, " ")
}

func (g Generique) extraire(body []byte, r Recherche) (Page, error) {
	doc, err := html(body)
	if err != nil {
		return Page{}, err
	}
	id := func(a *goquery.Selection) string { return g.groupes(a.AttrOr("href", ""))["id"] }
	var p Page
	vus := map[string]bool{}
	doc.Find("a[href]").Each(func(_ int, a *goquery.Selection) {
		gr := g.groupes(a.AttrOr("href", ""))
		if gr["id"] == "" || vus[gr["id"]] {
			return
		}
		vus[gr["id"]] = true

		// La carte : on remonte tant que le bloc parent ne contient pas une autre annonce.
		carte := a
		for niveau := 0; niveau < 8; niveau++ {
			parent := carte.Parent()
			if parent.Length() == 0 || goquery.NodeName(parent) == "body" || goquery.NodeName(parent) == "html" {
				break
			}
			autre := false
			parent.Find("a[href]").EachWithBreak(func(_ int, x *goquery.Selection) bool {
				if v := id(x); v != "" && v != gr["id"] {
					autre = true
				}
				return !autre
			})
			// Un bloc avec beaucoup de liens est un menu ou la page entière, pas une carte
			// (cas d'une liste qui ne contient qu'une seule annonce).
			if autre || parent.Find("a[href]").Length() > 15 {
				break
			}
			carte = parent
		}
		morceaux := morceauxTexte(carte)
		texte, barres := strings.Join(morceaux, " "), strings.Join(morceaux, " | ")

		l := model.Nouveau(g.nom, g.label)
		l.ID = gr["id"]
		l.URL = absolue(g.base, a.AttrOr("href", ""))
		l.Type = model.TypeDepuisTexte(gr["type"])
		if l.Type == "" && gr["type"] == "" {
			if l.Type = r.Type; l.Type == "" && len(morceaux) > 0 {
				debut := barres
				if len(debut) > 120 {
					debut = debut[:120]
				}
				l.Type = model.TypeDepuisTexte(debut)
			}
		}
		l.Prix = prixCarte(morceaux)
		l.Pieces, _ = strconv.Atoi(gr["pieces"])
		if len(gr["cp"]) == 5 {
			l.CodePostal = gr["cp"]
		} else if m := reCPParen.FindStringSubmatch(texte); m != nil {
			l.CodePostal = m[1]
		}
		l.Insee = strings.ToUpper(gr["insee"])
		l.Dept = geo.DeptDeCP(l.CodePostal)
		if l.Dept == "" {
			if l.Dept = gr["dept"]; l.Dept == "" && len(gr["cp"]) == 2 {
				l.Dept = gr["cp"]
			}
		}
		if gr["ville"] != "" {
			l.Ville = nomDepuisSlug(gr["ville"])
		} else if g.ville != nil {
			if m := g.ville.FindStringSubmatch(barres); m != nil {
				for i, nom := range g.ville.SubexpNames() {
					switch nom {
					case "ville":
						l.Ville = strings.TrimSpace(m[i])
					case "cp":
						l.CodePostal = m[i]
						l.Dept = geo.DeptDeCP(m[i])
					}
				}
			}
		}
		if l.Dept == "" && l.Ville != "" { // ville sans code postal : on cherche dans les départements de l'agence
			for _, d := range g.depts {
				if _, ok := geo.Localiser("", "", d, l.Ville); ok {
					l.Dept = d
					break
				}
			}
		}
		if g.chambres != nil {
			if m := g.chambres.FindStringSubmatch(barres); m != nil {
				l.Chambres, _ = strconv.Atoi(m[1])
			}
		}
		l.CompleterDepuisTexte(texte)     // surface, pièces, chambres, jardin, terrasse, étage, DPE
		if l.Surface == 0 && l.Prix > 0 { // "290 000 € (2 736 €/m²)" : la surface se déduit du prix au m²
			if m := rePrixM2.FindStringSubmatch(texte); m != nil {
				if parM2 := model.Entier(m[1]); parM2 > 0 {
					l.Surface = float64((l.Prix + parM2/2) / parM2)
				}
			}
		}
		if l.Pieces == 0 {
			if m := reTn.FindStringSubmatch(texte); m != nil {
				l.Pieces, _ = strconv.Atoi(m[1])
			}
		}
		if img := carte.Find("img").First(); img.Length() > 0 {
			src := img.AttrOr("data-src", img.AttrOr("src", ""))
			if src != "" && !strings.HasPrefix(src, "data:") {
				l.Image = absolue(g.base, src)
			}
		}
		if len(morceaux) > 0 {
			l.Titre = morceaux[0]
		}
		l.Description = texte
		if len(l.Description) > 400 {
			l.Description = l.Description[:400]
			for len(l.Description) > 0 && l.Description[len(l.Description)-1] >= 0x80 { // ne pas couper un caractère accentué
				l.Description = l.Description[:len(l.Description)-1]
			}
		}
		p.Annonces = append(p.Annonces, l)
	})
	// Le moteur s'arrête de lui-même à la première page vide, en erreur 404 ou déjà vue.
	p.Suivante = len(p.Annonces) > 0
	return p, nil
}
