package sites

import (
	"fmt"
	"regexp"
	"strings"

	"immo-scraper/internal/geo"
)

// Agences décrites pour le scraper générique (voir generique.go). Pour chacune : l'adresse des
// listes de biens À VENDRE et la forme de l'URL d'une fiche, dont on tire l'identifiant.

var bretagne = []string{"35", "22", "56", "44", "50", "53"}

func liste(cle, premiere, suite string) listeGen {
	return listeGen{cle: cle, premiere: premiere, suite: suite}
}

// Agences : sites d'agences pris en charge par le scraper générique.
func Agences() []Site {
	return []Site{
		// Foncia — national. /achat/calvados-14/maison puis /page-2 ; fiche /achat/cagny-14630/maison/00783269.htm
		Generique{nom: "foncia", label: "Foncia", base: "https://fr.foncia.com", depts: []string{"*"},
			parDept: func(d geo.Departement, typ string, page int, _ Requete) string {
				u := fmt.Sprintf("/achat/%s-%s/%s", d.Slug(), d.Code, typ)
				if page > 1 {
					u += fmt.Sprintf("/page-%d", page)
				}
				return u
			},
			lien: regexp.MustCompile(`^/achat/(?P<ville>[a-z0-9-]+?)-(?P<cp>\d{5}|\d{2})/(?P<type>[a-z-]+)/(?P<id>\d+)\.htm$`)},

		// Ouest-France Immo — portail des agences de l'Ouest. /acheter/maison/calvados-14/?page=2 ;
		// fiche /immobilier/vente/maison/bretteville-sur-odon-14-14101/21104200.htm (ville, département, code INSEE, id).
		// Chaque page répète une quinzaine d'annonces « à la une » ; au-delà de la dernière page il ne reste qu'elles.
		Generique{nom: "ouestfrance", label: "Ouest-France Immo", base: "https://www.ouestfrance-immo.com", depts: []string{"*"},
			parDept: func(d geo.Departement, typ string, page int, _ Requete) string {
				u := fmt.Sprintf("/acheter/%s/%s-%s/", typ, d.Slug(), strings.ToLower(d.Code))
				if page > 1 {
					u += fmt.Sprintf("?page=%d", page)
				}
				return u
			},
			lien: regexp.MustCompile(`^/immobilier/vente/(?P<type>[a-z-]+)/(?P<ville>[a-z0-9-]+?)-(?P<dept>\d{2}|2[ab])-(?P<insee>\d{5}|2[ab]\d{3})/(?P<id>\d+)\.htm$`)},

		// Kermarrec Habitation — Rennes, Saint-Malo, Vitré... /achat/ puis /achat/page/2/ ;
		// fiche /achat/maison/laille-35890/bien-61729804/
		Generique{nom: "kermarrec", label: "Kermarrec Habitation", base: "https://www.kermarrec-habitation.fr", depts: bretagne,
			listes: []listeGen{liste("achat", "/achat/", "/achat/page/%d/")},
			lien:   regexp.MustCompile(`^/achat/(?P<type>[a-z-]+)/(?P<ville>[a-z0-9-]+?)-(?P<cp>\d{5})/bien-(?P<id>\d+)/?$`)},

		// Giboire — /recherche-achat/maison/?pageNumber=2 ; fiche /achat/maison/rennes/maison-t4-rennes-flc26773-e/
		Generique{nom: "giboire", label: "Giboire", base: "https://www.giboire.com", depts: bretagne,
			listes: []listeGen{
				liste("maison", "/recherche-achat/maison/", "/recherche-achat/maison/?pageNumber=%d"),
				liste("appartement", "/recherche-achat/appartement/", "/recherche-achat/appartement/?pageNumber=%d"),
			},
			lien: regexp.MustCompile(`^/achat/(?P<type>maison|appartement)/(?P<ville>[a-z0-9-]+)/(?P<id>[a-z0-9-]+)/?$`)},

		// Guenno — /biens/achat?page=2 ; fiche /biens/achat/maison/tinteniac/T4/82938
		Generique{nom: "guenno", label: "Guenno Immobilier", base: "https://www.guenno.com", depts: bretagne,
			listes: []listeGen{liste("achat", "/biens/achat", "/biens/achat?page=%d")},
			lien:   regexp.MustCompile(`^/biens/achat/(?P<type>[a-z-]+)/(?P<ville>[a-z0-9-]+)/(?:T(?P<pieces>\d+))?/(?P<id>\d+)$`)},

		// La Française Immobilière — /achat/ puis /achat/page/2/ ; fiche /achat/vente-maison-t7-saint-sulpice-la-foret-61709972/
		// Carte : "Vente Maison T7 - Saint Sulpice la Forêt | ... | T7 | 132 m² | 4 | 393 672 €" (4 = chambres)
		Generique{nom: "lfi", label: "La Française Immobilière", base: "https://www.la-francaise-immobiliere.fr", depts: bretagne,
			listes:   []listeGen{liste("achat", "/achat/", "/achat/page/%d/")},
			lien:     regexp.MustCompile(`^/achat/vente-(?P<type>[a-z]+)-.*-(?P<id>\d{6,})/?$`),
			ville:    regexp.MustCompile(`^(?:[^|]*\| )?[^|]*? - (?P<ville>[^|]+?) \|`),
			chambres: regexp.MustCompile(`m² \| (\d+) \|`)},

		// Pigeault Immobilier — même structure : /achat/page/2/ ; fiche /achat/vente-t-4-rennes-60175803/
		Generique{nom: "pigeault", label: "Pigeault Immobilier", base: "https://www.pigeaultimmobilier.com", depts: bretagne,
			listes:   []listeGen{liste("achat", "/achat/", "/achat/page/%d/")},
			lien:     regexp.MustCompile(`^/achat/vente-.*-(?P<id>\d{6,})/?$`),
			ville:    regexp.MustCompile(`^(?:[^|]*\| )?[^|]*? - (?P<ville>[^|]+?) \|`),
			chambres: regexp.MustCompile(`m² \| (\d+) \|`)},

		// Crédit Agricole Immobilier (ancien) — liste nationale, peu d'annonces, une seule page :
		// /achat/recherche?sections=achat-ancien ; fiche /biens/achat-ancien/cai-hexa-10492
		// Carte : "Appartement | ... | T2 - 43m² | au prix de | 99 999 € | USSAC (19270) | ..."
		Generique{nom: "caimmobilier", label: "Crédit Agricole Immobilier", base: "https://www.ca-immobilier.fr", depts: []string{"*"},
			listes: []listeGen{liste("ancien", "/achat/recherche?sections=achat-ancien", "/achat/recherche?sections=achat-ancien&page=%d")},
			lien:   regexp.MustCompile(`^/biens/achat-ancien/(?P<id>[a-z0-9-]+)$`),
			ville:  regexp.MustCompile(`\| (?P<ville>[^|(]+?) \((?P<cp>\d{5})\)`)},

		// Afedim — recherche par département, budget dans l'URL ; surtout des programmes
		// (« À partir de 159 900 EUR | 20 lots »). Fiche .../programme/Appartement/st-martin-de-may-14/2-3-pieces/020637/Fiche
		Generique{nom: "afedim", label: "Afedim", base: "https://www.afedim.fr", depts: []string{"*"},
			parDept: func(d geo.Departement, typ string, page int, q Requete) string {
				if page > 1 {
					return "" // les résultats filtrés par budget tiennent sur une page
				}
				budget := q.PrixMax
				if budget <= 0 {
					budget = 2000000
				}
				nom := map[string]string{"maison": "Maison", "appartement": "Appartement"}[typ]
				return fmt.Sprintf("/fr/achat-immobilier/annonces/%s/%s-france/ancien-True/neuf-True/1-5-pieces/surface-0-500-m2/budget-0-%d-euros/rayon-10-km/disponible-4/options-/fisctvareduite-/Resultats",
					nom, d.Slug(), budget)
			},
			lien: regexp.MustCompile(`^/fr/achat-immobilier/annonces/[a-z]+/(?P<type>[A-Za-z]+)/(?P<ville>[a-z0-9-]+?)-(?P<dept>\d{2})/[^/]+/(?P<id>\d+)/Fiche$`)},
	}
}
