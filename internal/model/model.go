// Package model décrit une annonce immobilière, quel que soit le site d'origine.
package model

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Tri est un booléen à trois états : beaucoup de sites ne donnent pas l'info.
type Tri int8

const (
	Inconnu Tri = iota
	Oui
	Non
)

func TriDe(b bool) Tri {
	if b {
		return Oui
	}
	return Non
}

const (
	Maison      = "maison"
	Appartement = "appartement"
)

// Listing est une annonce normalisée.
type Listing struct {
	Site      string // identifiant technique du site (ex. "century21")
	SiteLabel string // nom affiché (ex. "Century 21")
	ID        string // identifiant de l'annonce SUR CE SITE (clé de dédoublonnage avec Site)
	URL       string
	Titre     string
	Type      string // "maison", "appartement" ou "" si inconnu

	Ville      string
	CodePostal string
	Dept       string // code département ("14", "2A"...)
	Insee      string
	Lat, Lon   float64 // 0 si inconnu

	Prix     int     // en euros, 0 si inconnu
	Surface  float64 // m², 0 si inconnu
	Pieces   int     // 0 si inconnu
	Chambres int     // -1 si inconnu

	Description string
	Image       string
	PublieLe    time.Time // zéro si le site ne donne pas la date

	DPE      string // "A".."G" ou ""
	Jardin   Tri
	Terrasse Tri
	Etage    int // pour un appartement : 0 = rez-de-chaussée, -1 = inconnu
}

// Nouveau renvoie une annonce avec les champs « inconnus » correctement initialisés.
func Nouveau(site, label string) Listing {
	return Listing{Site: site, SiteLabel: label, Chambres: -1, Etage: -1}
}

// Empreinte sert au dédoublonnage ENTRE sites : même type, même code postal (ou département),
// même prix, même surface arrondie => très probablement le même bien.
func (l *Listing) Empreinte() string {
	lieu := l.CodePostal
	if lieu == "" {
		lieu = l.Dept
	}
	if l.Prix == 0 || l.Surface == 0 || lieu == "" {
		return ""
	}
	return fmt.Sprintf("%s|%s|%d|%d", l.Type, lieu, l.Prix, int(l.Surface+0.5))
}

var (
	reNonChiffre = regexp.MustCompile(`[^0-9]`)
	reNombre     = regexp.MustCompile(`[0-9]+(?:[.,][0-9]+)?`)
	reChambres   = regexp.MustCompile(`(?i)(\d+)\s*chambres?`)
	rePieces     = regexp.MustCompile(`(?i)(\d+)\s*pi[èe]ces?`)
	// Le nombre ne doit pas être collé à une lettre : dans "T3 65 m²" la surface est 65, pas 365.
	reSurface  = regexp.MustCompile(`(?i)(?:^|[^0-9a-z])([0-9]{1,3}(?:[ \x{00a0}\x{202f}][0-9]{3})*(?:[.,][0-9]+)?|[0-9]+(?:[.,][0-9]+)?)\s*m\s*(?:²|2(?:[^0-9a-z]|$))`)
	reEtage    = regexp.MustCompile(`(?i)[ée]tage\s*:?\s*(\d+)`)
	reRDC      = regexp.MustCompile(`(?i)rez[- ]de[- ]chauss[ée]e|\brdc\b|plain[- ]pied`)
	reJardin   = regexp.MustCompile(`(?i)\bjardin`)
	reTerrasse = regexp.MustCompile(`(?i)\bterrasse`)
	reEspaces  = regexp.MustCompile(`\s+`)
	reDPE      = []*regexp.Regexp{
		regexp.MustCompile(`(?i)class[ée]e?\s+([A-G])\s+en\s+[ée]nergie`),
		regexp.MustCompile(`(?i)\bDPE\s*:?\s*\(?([A-G])\b`),
		regexp.MustCompile(`(?i)classe\s+[ée]nerg(?:ie|[ée]tique)\s*:?\s*\(?([A-G])\b`),
	}
)

// Entier extrait tous les chiffres d'un texte : "129 900 €" -> 129900.
func Entier(s string) int {
	n, _ := strconv.Atoi(reNonChiffre.ReplaceAllString(s, ""))
	return n
}

// Decimal lit le premier nombre d'un texte au format français : "122,50 m2" -> 122.5.
func Decimal(s string) float64 {
	s = strings.NewReplacer(" ", "", " ", "", " ", "").Replace(s)
	m := reNombre.FindString(s)
	f, _ := strconv.ParseFloat(strings.Replace(m, ",", ".", 1), 64)
	return f
}

// Propre supprime les espaces en trop (retours à la ligne, espaces insécables...).
func Propre(s string) string {
	s = strings.NewReplacer(" ", " ", " ", " ").Replace(s)
	return strings.TrimSpace(reEspaces.ReplaceAllString(s, " "))
}

// TypeDepuisTexte reconnaît "maison" ou "appartement" dans un libellé.
func TypeDepuisTexte(s string) string {
	s = strings.ToLower(s)
	switch {
	case strings.Contains(s, "appartement"), strings.Contains(s, "studio"), strings.Contains(s, "duplex"), s == "flat", s == "app":
		return Appartement
	case strings.Contains(s, "maison"), strings.Contains(s, "villa"), strings.Contains(s, "propri"), strings.Contains(s, "longère"), s == "house", s == "mai":
		return Maison
	}
	return ""
}

// CompleterDepuisTexte remplit les champs encore inconnus à partir d'un texte libre
// (titre, description, étiquettes). Ne remplace jamais une valeur déjà connue et ne
// déduit jamais un « non » : l'absence d'un mot ne prouve rien.
func (l *Listing) CompleterDepuisTexte(textes ...string) {
	t := strings.Join(textes, " \n ")
	if l.Chambres < 0 {
		if m := reChambres.FindStringSubmatch(t); m != nil {
			l.Chambres, _ = strconv.Atoi(m[1])
		}
	}
	if l.Pieces == 0 {
		if m := rePieces.FindStringSubmatch(t); m != nil {
			l.Pieces, _ = strconv.Atoi(m[1])
		}
	}
	if l.Surface == 0 {
		if m := reSurface.FindStringSubmatch(t); m != nil {
			l.Surface = Decimal(m[1])
		}
	}
	if l.Jardin == Inconnu && reJardin.MatchString(t) {
		l.Jardin = Oui
	}
	if l.Terrasse == Inconnu && reTerrasse.MatchString(t) {
		l.Terrasse = Oui
	}
	if l.Etage < 0 && l.Type == Appartement {
		if m := reEtage.FindStringSubmatch(t); m != nil {
			l.Etage, _ = strconv.Atoi(m[1])
		} else if reRDC.MatchString(t) {
			l.Etage = 0
		}
	}
	if l.DPE == "" {
		for _, re := range reDPE {
			if m := re.FindStringSubmatch(t); m != nil {
				l.DPE = strings.ToUpper(m[1])
				break
			}
		}
	}
}

// DPEDepuisValeurs calcule la lettre DPE (règles 2021 : la plus mauvaise des deux échelles)
// à partir de la consommation (kWh/m²/an) et des émissions (kg CO2/m²/an).
func DPEDepuisValeurs(conso, ges float64) string {
	if conso <= 0 {
		return ""
	}
	classe := func(v float64, seuils []float64) int {
		for i, s := range seuils {
			if v <= s {
				return i
			}
		}
		return len(seuils)
	}
	c := classe(conso, []float64{70, 110, 180, 250, 330, 420})
	if ges > 0 {
		if g := classe(ges, []float64{6, 11, 30, 50, 70, 100}); g > c {
			c = g
		}
	}
	return string(rune('A' + c))
}
