package geo

import (
	"fmt"
	"math"
	"sort"
	"sync"
)

// Zone de recherche : un département entier (RayonKm == 0) ou un cercle autour d'un point.
type Zone struct {
	Dept    string
	Centre  Point
	RayonKm float64
}

func communesDe(dept string) []commune {
	charger()
	vus := map[string]bool{}
	var out []commune
	for _, c := range communes {
		if c.cp != "" && DeptDeInsee(c.insee) == dept && !vus[c.insee] {
			vus[c.insee] = true
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].insee < out[j].insee })
	return out
}

// CPProche renvoie le code postal de la commune du département la plus proche du point.
func CPProche(p Point, dept string) string {
	meilleur, dist := "", math.MaxFloat64
	for _, c := range communesDe(dept) {
		if d := Distance(p, c.p); d < dist {
			meilleur, dist = c.cp, d
		}
	}
	return meilleur
}

var (
	couvMu    sync.Mutex
	couvCache = map[string][]string{}
)

// CouvertureZone renvoie des codes postaux tels que toute commune de la zone (département
// entier, ou partie du département située dans le cercle) soit à moins de pasKm de l'un d'eux.
// Sert aux sites qui ne savent chercher qu'« autour d'un code postal ».
func CouvertureZone(z Zone, pasKm float64) []string {
	cle := fmt.Sprintf("%s|%.4f|%.4f|%.0f|%.0f", z.Dept, z.Centre.Lat, z.Centre.Lon, z.RayonKm, pasKm)
	couvMu.Lock()
	defer couvMu.Unlock()
	if v, ok := couvCache[cle]; ok {
		return v
	}
	var cs []commune
	for _, c := range communesDe(z.Dept) {
		if z.RayonKm == 0 || Distance(c.p, z.Centre) <= z.RayonKm {
			cs = append(cs, c)
		}
	}
	reste := make([]bool, len(cs))
	nReste := len(cs)
	for i := range reste {
		reste[i] = true
	}
	var out []string
	for nReste > 0 {
		meilleur, gain := -1, 0
		for i := range cs {
			g := 0
			for j := range cs {
				if reste[j] && Distance(cs[i].p, cs[j].p) <= pasKm {
					g++
				}
			}
			if g > gain {
				meilleur, gain = i, g
			}
		}
		if meilleur < 0 {
			break
		}
		for j := range cs {
			if reste[j] && Distance(cs[meilleur].p, cs[j].p) <= pasKm {
				reste[j] = false
				nReste--
			}
		}
		out = append(out, cs[meilleur].cp)
	}
	couvCache[cle] = out
	return out
}

// CommuneProche renvoie le nom et le code postal de la commune la plus proche du point.
func CommuneProche(p Point) (nom, cp string) {
	charger()
	dist := math.MaxFloat64
	for _, c := range communes {
		if c.cp == "" {
			continue
		}
		if d := Distance(p, c.p); d < dist {
			nom, cp, dist = c.nom, c.cp, d
		}
	}
	return nom, cp
}
