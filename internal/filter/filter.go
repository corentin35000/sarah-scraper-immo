// Package filter applique les filtres de config.yaml à une annonce.
package filter

import (
	"fmt"
	"sort"

	"immo-scraper/internal/config"
	"immo-scraper/internal/geo"
	"immo-scraper/internal/model"
)

type zone struct {
	dept   string
	centre geo.Point
	rayon  float64 // 0 = département entier
	nom    string
}

type Filtre struct {
	f     config.Filtres
	zones []zone
	depts []geo.Departement
}

// Resultat : OK=false => l'annonce est écartée (Motif dit pourquoi).
// AVerifier liste les critères que le site ne permet pas de contrôler.
type Resultat struct {
	OK        bool
	Motif     string
	AVerifier []string
}

// Nouveau résout les zones (ville -> coordonnées) et calcule les départements à interroger.
func Nouveau(c *config.Config) (*Filtre, error) {
	fl := &Filtre{f: c.Filtres}
	codes := map[string]bool{}
	for _, z := range c.Zones {
		d, ok := geo.Dept(z.Departement)
		if !ok {
			return nil, fmt.Errorf("zone : département %q inconnu", z.Departement)
		}
		if z.Ville == "" {
			fl.zones = append(fl.zones, zone{dept: d.Code, nom: d.Nom})
			codes[d.Code] = true
			continue
		}
		p, ok := geo.Localiser("", "", d.Code, z.Ville)
		if !ok {
			return nil, fmt.Errorf("zone : ville %q introuvable dans le département %s (vérifier l'orthographe)", z.Ville, d.Code)
		}
		fl.zones = append(fl.zones, zone{dept: d.Code, centre: p, rayon: z.RayonKm, nom: z.Ville})
		codes[d.Code] = true
	}
	for code := range codes {
		if d, ok := geo.Dept(code); ok {
			fl.depts = append(fl.depts, d)
		}
	}
	sort.Slice(fl.depts, func(i, j int) bool { return fl.depts[i].Code < fl.depts[j].Code })
	return fl, nil
}

// Departements : départements que les scrapers doivent interroger.
func (fl *Filtre) Departements() []geo.Departement { return fl.depts }

func (fl *Filtre) Types() []string { return fl.f.Types }

// Zones : les zones de config.yaml, pour les sites qui cherchent autour d'un code postal.
func (fl *Filtre) Zones() []geo.Zone {
	var out []geo.Zone
	for _, z := range fl.zones {
		out = append(out, geo.Zone{Dept: z.dept, Centre: z.centre, RayonKm: z.rayon})
	}
	return out
}

func (fl *Filtre) dansZone(l *model.Listing) (bool, string) {
	dept := l.Dept
	if dept == "" {
		dept = geo.DeptDeCP(l.CodePostal)
	}
	var p geo.Point
	localise := false
	if l.Lat != 0 || l.Lon != 0 {
		p, localise = geo.Point{Lat: l.Lat, Lon: l.Lon}, true
	} else {
		p, localise = geo.Localiser(l.Insee, l.CodePostal, dept, l.Ville)
	}
	rayonPossible := false
	for _, z := range fl.zones {
		if z.rayon == 0 {
			if dept == z.dept {
				return true, ""
			}
			continue
		}
		// Un cercle ne déborde pas de son département : « 35, 20 km autour de Fougères »
		// ne retient pas les communes de Mayenne.
		if dept != "" && dept != z.dept {
			continue
		}
		rayonPossible = true
		if localise && geo.Distance(p, z.centre) <= z.rayon {
			return true, ""
		}
	}
	if rayonPossible && !localise {
		return false, fmt.Sprintf("commune non localisée (%s %s)", l.CodePostal, l.Ville)
	}
	return false, "hors zone"
}

func contient(liste []string, v string) bool {
	for _, x := range liste {
		if x == v {
			return true
		}
	}
	return false
}

// Verifier applique tous les filtres.
func (fl *Filtre) Verifier(l *model.Listing) Resultat {
	f := fl.f
	non := func(format string, a ...any) Resultat { return Resultat{Motif: fmt.Sprintf(format, a...)} }

	if l.Type == "" || !contient(f.Types, l.Type) {
		return non("type %q non recherché", l.Type)
	}
	if l.Prix <= 0 {
		return non("prix inconnu")
	}
	if l.Prix > f.PrixMax || l.Prix < f.PrixMin {
		return non("prix %d € hors budget", l.Prix)
	}
	var av []string
	switch {
	case l.Surface == 0:
		av = append(av, "surface")
	case l.Surface < f.SurfaceMin || (f.SurfaceMax > 0 && l.Surface > f.SurfaceMax):
		return non("surface %.0f m² hors critères", l.Surface)
	}
	switch {
	case l.Pieces == 0:
		if f.PiecesMin > 0 {
			av = append(av, "nombre de pièces")
		}
	case l.Pieces < f.PiecesMin:
		return non("%d pièces < %d", l.Pieces, f.PiecesMin)
	}
	switch {
	case l.Chambres < 0:
		if f.ChambresMin > 0 {
			av = append(av, "nombre de chambres")
		}
	case l.Chambres < f.ChambresMin:
		return non("%d chambres < %d", l.Chambres, f.ChambresMin)
	}
	if ok, motif := fl.dansZone(l); !ok {
		return non("%s", motif)
	}

	return Resultat{OK: true, AVerifier: av}
}
