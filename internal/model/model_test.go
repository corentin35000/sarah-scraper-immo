package model

import "testing"

func TestNombres(t *testing.T) {
	if Entier("129 900 €") != 129900 || Entier("Nous consulter") != 0 {
		t.Error("Entier")
	}
	if Decimal("122,50 m2") != 122.5 || Decimal("1 000 m²") != 1000 || Decimal("") != 0 {
		t.Error("Decimal")
	}
}

func TestCompleterDepuisTexte(t *testing.T) {
	l := Nouveau("s", "S")
	l.Type = Appartement
	l.CompleterDepuisTexte("Bel appartement de 3 pièces, 62,5 m², 2 chambres, au rez-de-chaussée avec terrasse. DPE : D")
	if l.Chambres != 2 || l.Pieces != 3 || l.Surface != 62.5 || l.Etage != 0 || l.Terrasse != Oui || l.Jardin != Inconnu || l.DPE != "D" {
		t.Errorf("résultat inattendu : %+v", l)
	}
	l3 := Nouveau("s", "S")
	l3.CompleterDepuisTexte("Vente Appartement T3 - Rennes T3 65 m² 2")
	if l3.Surface != 65 {
		t.Errorf("surface après « T3 » : %v", l3.Surface)
	}
	l4 := Nouveau("s", "S")
	l4.CompleterDepuisTexte("Maison sur terrain, 1 250 m2 habitables")
	if l4.Surface != 1250 {
		t.Errorf("surface avec séparateur de milliers : %v", l4.Surface)
	}
	l2 := Nouveau("s", "S")
	l2.Chambres = 4
	l2.CompleterDepuisTexte("2 chambres")
	if l2.Chambres != 4 {
		t.Error("une valeur connue ne doit pas être remplacée")
	}
}

func TestDPEDepuisValeurs(t *testing.T) {
	for _, c := range []struct {
		conso, ges float64
		lettre     string
	}{{50, 3, "A"}, {161, 5, "C"}, {161, 60, "E"}, {294, 69, "E"}, {664, 27, "G"}, {0, 10, ""}} {
		if got := DPEDepuisValeurs(c.conso, c.ges); got != c.lettre {
			t.Errorf("DPE(%v, %v) = %q, attendu %q", c.conso, c.ges, got, c.lettre)
		}
	}
}

func TestEmpreinte(t *testing.T) {
	a, b := Nouveau("x", "X"), Nouveau("y", "Y")
	a.Type, a.CodePostal, a.Prix, a.Surface = Maison, "14100", 120000, 83.4
	b.Type, b.CodePostal, b.Prix, b.Surface = Maison, "14100", 120000, 83
	if a.Empreinte() == "" || a.Empreinte() != b.Empreinte() {
		t.Errorf("empreintes : %q / %q", a.Empreinte(), b.Empreinte())
	}
	b.Prix = 0
	if b.Empreinte() != "" {
		t.Error("pas d'empreinte sans prix")
	}
}
