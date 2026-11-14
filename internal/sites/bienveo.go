package sites

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"immo-scraper/internal/fetch"
	"immo-scraper/internal/geo"
	"immo-scraper/internal/model"
)

// Bienveo — https://www.bienveo.fr (ventes des bailleurs sociaux)
//
// Page par région : /rechercher/vente-normandie?page=2 (15 offres par page). Les données sont
// dans <script id="__NEXT_DATA__"> : props.pageProps.defaultSearchResponse.hits.hits[]._source.
// L'identifiant est "reference", repris dans l'URL /offre/<titre>/<reference>. Chaque offre
// donne sa date de création et ses coordonnées (pas le nom de la commune : on prend la plus proche).
type Bienveo struct{}

func (Bienveo) Nom() string   { return "bienveo" }
func (Bienveo) Label() string { return "Bienveo" }
func (Bienveo) Infos() Infos  { return Infos{} }

// Une recherche par région présente dans les zones.
func (Bienveo) Recherches(depts []geo.Departement, _ []string) []Recherche {
	var out []Recherche
	vues := map[string]bool{}
	for _, d := range depts {
		if r := d.SlugRegion(); !vues[r] {
			vues[r] = true
			out = append(out, Recherche{Cle: r})
		}
	}
	return out
}

func (s Bienveo) Page(ctx context.Context, c *fetch.Client, r Recherche, _ Requete, page int) (Page, error) {
	u := "https://www.bienveo.fr/rechercher/vente-" + r.Cle
	if page > 1 {
		u += fmt.Sprintf("?page=%d", page)
	}
	body, err := c.Get(ctx, u)
	if err != nil {
		return Page{}, err
	}
	return s.extraire(body)
}

var reNextData = regexp.MustCompile(`(?s)<script id="__NEXT_DATA__"[^>]*>(.*?)</script>`)

func (s Bienveo) extraire(body []byte) (Page, error) {
	m := reNextData.FindSubmatch(body)
	if m == nil {
		return Page{}, erreurStructure(s.Nom(), "script __NEXT_DATA__ absent")
	}
	var nd struct {
		Props struct {
			PageProps struct {
				Reponse struct {
					Hits struct {
						Hits []struct {
							Source struct {
								Reference   string         `json:"reference"`
								Title       string         `json:"title"`
								Type        string         `json:"type"`
								Price       any            `json:"price"`
								Description string         `json:"description"`
								CreatedAt   string         `json:"createdAt"`
								Location    map[string]any `json:"location"`
								Data        map[string]any `json:"data"`
								Media       struct {
									Pictures []any `json:"pictures"`
								} `json:"mediaSupports"`
							} `json:"_source"`
						} `json:"hits"`
					} `json:"hits"`
				} `json:"defaultSearchResponse"`
			} `json:"pageProps"`
		} `json:"props"`
	}
	if err := json.Unmarshal(m[1], &nd); err != nil {
		return Page{}, erreurStructure(s.Nom(), "__NEXT_DATA__ illisible")
	}
	var p Page
	for _, h := range nd.Props.PageProps.Reponse.Hits.Hits {
		o := h.Source
		if o.Reference == "" {
			continue
		}
		l := model.Nouveau(s.Nom(), s.Label())
		l.ID = o.Reference
		var segments []string
		for _, seg := range strings.Split(o.Title, "/") {
			segments = append(segments, url.PathEscape(seg))
		}
		l.URL = "https://www.bienveo.fr/offre/" + strings.Join(segments, "/") + "/" + url.PathEscape(o.Reference)
		l.Titre = o.Title
		l.Type = model.TypeDepuisTexte(o.Type + " " + o.Title)
		l.Prix = int(nombre(o.Price))
		l.Description = model.Propre(o.Description)
		l.PublieLe = date(o.CreatedAt)
		l.Lat, l.Lon = nombre(o.Location["lat"]), nombre(o.Location["lon"])
		if l.Lat != 0 || l.Lon != 0 {
			l.Ville, l.CodePostal = geo.CommuneProche(geo.Point{Lat: l.Lat, Lon: l.Lon})
			l.Dept = geo.DeptDeCP(l.CodePostal)
		}
		// Les noms exacts des champs de "data" varient : on reconnaît surface, pièces et chambres.
		for cle, v := range o.Data {
			k, n := strings.ToLower(cle), nombre(v)
			switch {
			case n <= 0:
			case strings.Contains(k, "chambre"):
				l.Chambres = int(n)
			case strings.Contains(k, "piece"):
				l.Pieces = int(n)
			case strings.Contains(k, "surface") && !strings.Contains(k, "terrain") && !strings.Contains(k, "jardin") && l.Surface == 0:
				l.Surface = n
			}
		}
		if len(o.Media.Pictures) > 0 {
			switch pic := o.Media.Pictures[0].(type) {
			case string:
				l.Image = pic
			case map[string]any:
				l.Image = chaine(pic["url"])
			}
		}
		l.CompleterDepuisTexte(o.Title, l.Description)
		p.Annonces = append(p.Annonces, l)
	}
	p.Suivante = len(p.Annonces) > 0
	return p, nil
}
