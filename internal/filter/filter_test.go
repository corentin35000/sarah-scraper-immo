package filter

import (
	"strings"
	"testing"

	"immo-scraper/internal/config"
	"immo-scraper/internal/model"
)

func filtreDeTest(t *testing.T) *Filtre {
	t.Helper()
	cfg, err := config.Charger("../../config/config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	f, err := Nouveau(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func maison(ville, cp string, prix int) model.Listing {
	l := model.Nouveau("test", "Test")
	l.ID, l.Type, l.Ville, l.CodePostal = "1", model.Maison, ville, cp
	l.Prix, l.Surface, l.Pieces, l.Chambres = prix, 80, 4, 2
	l.Jardin, l.DPE = model.Oui, "D"
	return l
}

func TestDepartementsInterroges(t *testing.T) {
	var codes []string
	for _, d := range filtreDeTest(t).Departements() {
		codes = append(codes, d.Code)
	}
	if got := strings.Join(codes, ","); got != "14,27,35,50,61,76" {
		t.Errorf("départements : %s", got)
	}
}

func TestFiltres(t *testing.T) {
	f := filtreDeTest(t)
	cas := []struct {
		nom   string
		l     func() model.Listing
		ok    bool
		motif string // sous-chaîne attendue du motif de rejet
	}{
		{"Calvados entier", func() model.Listing { return maison("Lisieux", "14100", 120000) }, true, ""},
		{"Eure entière", func() model.Listing { return maison("Pont-Audemer", "27500", 120000) }, true, ""},
		{"prix au plafond", func() model.Listing { return maison("Caen", "14000", 135000) }, true, ""},
		{"trop cher", func() model.Listing { return maison("Caen", "14000", 135001) }, false, "budget"},
		{"prix inconnu", func() model.Listing { return maison("Caen", "14000", 0) }, false, "prix inconnu"},
		{"trop petit", func() model.Listing { l := maison("Caen", "14000", 100000); l.Surface = 49; return l }, false, "surface"},
		{"2 pièces", func() model.Listing { l := maison("Caen", "14000", 100000); l.Pieces = 2; return l }, false, "pièces"},
		{"1 chambre", func() model.Listing { l := maison("Caen", "14000", 100000); l.Chambres = 1; return l }, false, "chambres"},
		{"DPE G : plus de filtre sur le DPE", func() model.Listing { l := maison("Caen", "14000", 100000); l.DPE = "G"; return l }, true, ""},
		{"terrain", func() model.Listing { l := maison("Caen", "14000", 100000); l.Type = ""; return l }, false, "type"},
		{"Argentan", func() model.Listing { return maison("ARGENTAN", "61200", 100000) }, true, ""},
		{"Sai, 3 km d'Argentan, sans code postal (Century 21)", func() model.Listing { l := maison("SAI", "", 100000); l.Dept = "61"; return l }, true, ""},
		{"Alençon, à 40 km d'Argentan", func() model.Listing { return maison("Alençon", "61000", 100000) }, true, ""},
		{"Mortagne-au-Perche, Orne à 70 km d'Argentan", func() model.Listing { return maison("Mortagne-au-Perche", "61400", 100000) }, false, "hors zone"},
		{"Le Havre", func() model.Listing { return maison("Le Havre", "76600", 100000) }, true, ""},
		{"Rouen, Seine-Maritime hors secteur du Havre", func() model.Listing { return maison("Rouen", "76000", 100000) }, false, "hors zone"},
		{"Avranches", func() model.Listing { return maison("Avranches", "50300", 100000) }, true, ""},
		{"Cherbourg, Manche hors secteur d'Avranches", func() model.Listing { return maison("Cherbourg-Octeville", "50100", 100000) }, false, "hors zone"},
		{"Fougères", func() model.Listing { return maison("Fougères", "35300", 100000) }, true, ""},
		{"Saint-Malo écrit ST MALO", func() model.Listing { return maison("ST MALO", "35400", 100000) }, true, ""},
		{"Paris", func() model.Listing { return maison("Paris", "75011", 100000) }, false, "hors zone"},
		{"coordonnées fournies par le site (à plus de 40 km d'Argentan)", func() model.Listing {
			l := maison("Lieu inconnu", "61400", 100000)
			l.Lat, l.Lon = 48.52, 0.55
			return l
		}, false, "hors zone"},
		{"commune introuvable dans un département à cercle", func() model.Listing { l := maison("Ville Imaginaire", "", 100000); l.Dept = "61"; return l }, false, "non localisée"},
		{"appartement en étage sans extérieur : plus de filtre", func() model.Listing {
			l := maison("Caen", "14000", 100000)
			l.Type, l.Etage, l.Jardin = model.Appartement, 2, model.Inconnu
			return l
		}, true, ""},
		{"Rennes est à moins de 40 km de Vitré", func() model.Listing { return maison("Rennes", "35000", 100000) }, true, ""},
		{"Redon, sud de l'Ille-et-Vilaine", func() model.Listing { return maison("Redon", "35600", 100000) }, false, "hors zone"},
	}
	for _, c := range cas {
		l := c.l()
		r := f.Verifier(&l)
		if r.OK != c.ok {
			t.Errorf("%s : OK=%v (motif %q), attendu %v", c.nom, r.OK, r.Motif, c.ok)
		}
		if !c.ok && !strings.Contains(r.Motif, c.motif) {
			t.Errorf("%s : motif %q, attendu contenant %q", c.nom, r.Motif, c.motif)
		}
		if c.ok && len(r.AVerifier) != 0 {
			t.Errorf("%s : rien à vérifier attendu, obtenu %v", c.nom, r.AVerifier)
		}
	}
}

func TestAVerifier(t *testing.T) {
	f := filtreDeTest(t)
	l := model.Nouveau("test", "Test") // tout ce qui est facultatif est inconnu
	l.Type, l.Ville, l.CodePostal, l.Prix, l.Surface, l.Pieces = model.Appartement, "Caen", "14000", 90000, 60, 3
	r := f.Verifier(&l)
	if !r.OK {
		t.Fatalf("devrait passer avec des mentions à vérifier, motif %q", r.Motif)
	}
	got := strings.Join(r.AVerifier, "|")
	if got != "nombre de chambres" {
		t.Errorf("à vérifier : %s", got)
	}
}
