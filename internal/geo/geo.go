// Package geo : départements, communes (coordonnées embarquées) et calculs de distance.
//
// Données communes : codes postaux La Poste (ODbL) + tracés IGN Admin Express (Licence Ouverte),
// via les dépôts GitHub high54/Communes-France-JSON et gregoiredavid/france-geojson.
package geo

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/csv"
	"math"
	"strconv"
	"strings"
	"sync"
)

//go:embed data/communes.csv.gz
var communesGz []byte

type Point struct{ Lat, Lon float64 }

type commune struct {
	insee, cp, nom string
	p              Point
}

var (
	once       sync.Once
	communes   []commune
	parInsee   map[string]Point
	parCPNom   map[string]Point
	parDeptNom map[string]Point
	parCP      map[string]Point
)

func charger() {
	once.Do(func() {
		parInsee, parCPNom, parDeptNom, parCP = map[string]Point{}, map[string]Point{}, map[string]Point{}, map[string]Point{}
		zr, err := gzip.NewReader(bytes.NewReader(communesGz))
		if err != nil {
			return
		}
		rows, err := csv.NewReader(zr).ReadAll()
		if err != nil {
			return
		}
		for _, r := range rows {
			if len(r) < 5 {
				continue
			}
			lat, _ := strconv.ParseFloat(r[3], 64)
			lon, _ := strconv.ParseFloat(r[4], 64)
			c := commune{insee: r[0], cp: r[1], nom: r[2], p: Point{lat, lon}}
			communes = append(communes, c)
			if _, ok := parInsee[c.insee]; !ok {
				parInsee[c.insee] = c.p
			}
			if c.cp != "" {
				parCPNom[c.cp+"|"+c.nom] = c.p
				if _, ok := parCP[c.cp]; !ok {
					parCP[c.cp] = c.p
				}
			}
			k := DeptDeInsee(c.insee) + "|" + c.nom
			if _, ok := parDeptNom[k]; !ok {
				parDeptNom[k] = c.p
			}
		}
	})
}

// Localiser retrouve les coordonnées d'une commune à partir de ce que le site fournit.
// Ordre : code INSEE, puis (code postal + nom), puis (département + nom), puis code postal seul.
func Localiser(insee, cp, dept, ville string) (Point, bool) {
	charger()
	if p, ok := parInsee[insee]; ok && insee != "" {
		return p, true
	}
	nom := Normaliser(ville)
	if cp != "" && nom != "" {
		if p, ok := parCPNom[cp+"|"+nom]; ok {
			return p, true
		}
	}
	if dept == "" {
		dept = DeptDeCP(cp)
	}
	if dept != "" && nom != "" {
		if p, ok := parDeptNom[dept+"|"+nom]; ok {
			return p, true
		}
	}
	if p, ok := parCP[cp]; ok && cp != "" {
		return p, true
	}
	return Point{}, false
}

// Distance renvoie la distance à vol d'oiseau en kilomètres (formule de haversine).
func Distance(a, b Point) float64 {
	const r = 6371.0
	rad := math.Pi / 180
	dLat, dLon := (b.Lat-a.Lat)*rad, (b.Lon-a.Lon)*rad
	h := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(a.Lat*rad)*math.Cos(b.Lat*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * r * math.Asin(math.Sqrt(h))
}

func DeptDeInsee(insee string) string {
	if len(insee) < 2 {
		return ""
	}
	return insee[:2]
}

// DeptDeCP déduit le département du code postal (Corse : 20xxx -> 2A ou 2B).
func DeptDeCP(cp string) string {
	if len(cp) != 5 {
		return ""
	}
	if cp[:2] == "20" {
		if cp < "20200" {
			return "2A"
		}
		return "2B"
	}
	return cp[:2]
}

var sansAccent = strings.NewReplacer(
	"à", "a", "â", "a", "ä", "a", "á", "a", "ã", "a", "å", "a", "ç", "c",
	"é", "e", "è", "e", "ê", "e", "ë", "e", "í", "i", "ì", "i", "î", "i", "ï", "i",
	"ñ", "n", "ó", "o", "ò", "o", "ô", "o", "ö", "o", "õ", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u", "ý", "y", "ÿ", "y", "œ", "oe", "æ", "ae",
	"À", "a", "Â", "a", "Ä", "a", "Ç", "c", "É", "e", "È", "e", "Ê", "e", "Ë", "e",
	"Î", "i", "Ï", "i", "Ô", "o", "Ö", "o", "Ù", "u", "Û", "u", "Ü", "u", "Œ", "oe", "Æ", "ae",
)

func mots(s string) []string {
	s = strings.ToLower(sansAccent.Replace(s))
	return strings.FieldsFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
}

// Normaliser met un nom de commune sous une forme comparable :
// "Saint-Contest", "ST CONTEST" et "st contest" donnent tous "SAINT CONTEST".
func Normaliser(s string) string {
	m := mots(s)
	for i, t := range m {
		switch t {
		case "st":
			m[i] = "saint"
		case "ste":
			m[i] = "sainte"
		}
	}
	return strings.ToUpper(strings.Join(m, " "))
}

// Slug : "Seine-Maritime" -> "seine-maritime", "Côte-d'Or" -> "cote-d-or".
func Slug(s string) string { return strings.Join(mots(s), "-") }
