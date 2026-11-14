package sites

import (
	"strings"
	"testing"

	"immo-scraper/internal/geo"
	"immo-scraper/internal/model"
)

func agence(t *testing.T, nom string) Generique {
	t.Helper()
	for _, s := range Agences() {
		if s.Nom() == nom {
			return s.(Generique)
		}
	}
	t.Fatalf("agence %s inconnue", nom)
	return Generique{}
}

// Les extraits reprennent les liens et les textes de carte relevés sur chaque site.
func page(cartes ...string) []byte {
	return []byte(`<html><body><header><a href="/">Accueil</a><a href="/contact">Contact</a></header><main><div class="liste">` +
		strings.Join(cartes, "\n") + `</div></main><footer><a href="/mentions-legales">Mentions</a></footer></body></html>`)
}

func carte(href string, morceaux ...string) string {
	var b strings.Builder
	b.WriteString(`<article class="col"><a href="` + href + `"><img src="/photo.jpg" alt=""></a><div>`)
	for _, m := range morceaux {
		b.WriteString("<span>" + m + "</span>")
	}
	b.WriteString(`</div><a class="btn" href="` + href + `">Voir le bien</a></article>`)
	return b.String()
}

func TestAgencesGeneriques(t *testing.T) {
	type attendu struct {
		id, typ, ville, cp, dept string
		prix, pieces, chambres   int
		surface                  float64
	}
	cas := []struct {
		agence string
		html   []byte
		att    []attendu
	}{
		{"kermarrec", page(
			carte("/achat/appartement/nantes-44000/bien-59756620/", "Exclusif", "Appartement", "129 000 € HAI", "Nantes", "2 pièces", "46 m² environ"),
			carte("https://www.kermarrec-habitation.fr/achat/maison/laille-35890/bien-61729804/", "Maison", "285 000 € HAI", "Laillé", "5 pièces", "110 m² environ"),
		), []attendu{
			{"59756620", model.Appartement, "Nantes", "44000", "44", 129000, 2, -1, 46},
			{"61729804", model.Maison, "Laille", "35890", "35", 285000, 5, -1, 110},
		}},
		{"giboire", page(
			carte("https://www.giboire.com/achat/maison/pace/maison-t7-pace-mbo26625e/", "Exclusivité", "Maison T7", "PACÉ ( 35740 )", "563 300 €", "160 m2", "5 chambres", "Ou à partir de", "2 730 € par mois", "(1)"),
		), []attendu{{"maison-t7-pace-mbo26625e", model.Maison, "Pace", "35740", "35", 563300, 7, 5, 160}}},
		{"foncia", page(
			carte("/achat/saint-clair-de-halouze-61490/maison/00874768.htm", "Exclusivité Foncia", "x7", "102 600 €", "À vendre Maison 3 pièces 73.31 m² - Saint-clair-de-halouze 61490", "73,31 m²", "2 chambres", "Saint-Clair-de-Halouze (61490)"),
			carte("/achat/saint-pierre-en-auge-14/maison/00835495.htm", "x21", "185 000 €", "À vendre Maison 6 pièces 145 m² - Saint-pierre-en-auge 14140", "4 chambres", "Saint-Pierre-en-Auge (14140)"),
		), []attendu{
			{"00874768", model.Maison, "Saint Clair de Halouze", "61490", "61", 102600, 3, 2, 73.31},
			{"00835495", model.Maison, "Saint Pierre en Auge", "14140", "14", 185000, 6, 4, 145},
		}},
		{"guenno", page(
			carte("/biens/achat/maison/tinteniac/T4/82938", "249 900 €", "Achat Maison", "TINTENIAC", "4", "95 M2"),
			carte("/biens/achat/garage/rennes//73859", "19 495 €", "Achat Garage Thabor", "RENNES", "1", "11 M2"),
		), []attendu{
			{"82938", model.Maison, "Tinteniac", "", "35", 249900, 4, -1, 95},
			{"73859", "", "Rennes", "", "35", 19495, 0, -1, 11},
		}},
		{"lfi", page(
			carte("/achat/vente-maison-t7-saint-sulpice-la-foret-61709972/", "Vente Maison T7 - Saint Sulpice la Forêt", "Saint Sulpice la Forêt", "T7", "132 m²", "4", "393 672 €"),
			carte("/achat/vente-appartement-t3-rennes-61180797/", "Vente Appartement T3 - Rennes", "Rennes / Patton (Les Gayeulles)", "T3", "65 m²", "2", "240 810 €"),
		), []attendu{
			{"61709972", model.Maison, "Saint Sulpice la Forêt", "", "35", 393672, 7, 4, 132},
			{"61180797", model.Appartement, "Rennes", "", "35", 240810, 3, 2, 65},
		}},
		{"pigeault", page(
			carte("/achat/vente-t-4-rennes-60175803/", "Favoris", "Vente Appartement T 4 - Rennes", "Rennes (Thabor)", "764 310 €"),
		), []attendu{{"60175803", model.Appartement, "Rennes", "", "35", 764310, 4, -1, 0}}},
		{"caimmobilier", page(
			carte("/biens/achat-ancien/cai-hexa-10492", "Appartement", "Découvrir ce bien", "T2 - 43m²", "au prix de", "99 999 €", "USSAC (19270)", "Parking", "Balcon"),
		), []attendu{{"cai-hexa-10492", model.Appartement, "USSAC", "19270", "19", 99999, 2, -1, 43}}},
		{"afedim", page(
			carte("/fr/achat-immobilier/annonces/programme/Appartement/st-martin-de-may-14/2-3-pieces/020637/Fiche", "Ajouter aux favoris", "Appartements - du 2 au 3 pièces", "ST MARTIN DE MAY", "À partir de", "159 900", "EUR", "20 lots", "RE2020"),
		), []attendu{{"020637", model.Appartement, "St Martin de May", "", "14", 159900, 3, -1, 0}}},
		{"ouestfrance", page(
			carte("/immobilier/vente/maison/bretteville-sur-odon-14-14101/21104200.htm", "11", "Vente maison 4 pièces", "Bretteville-sur-Odon 14", "290 000 €", "(2 736 €/m²)", "Votre agence vous propose de découvrir cette agréable maison"),
		), []attendu{{"21104200", model.Maison, "Bretteville Sur Odon", "", "14", 290000, 4, -1, 106}}},
	}
	nestenn := page(carte("appartement-2-pieces-a-vendre-a-caen-confort-et-proximite-assures-ref-39677382",
		"EXCLU", "14000 CAEN", "Appartement à vendre", "56m²", "2 pièces", "1 chambre", "162 000 €"))
	if p, err := nestennCartes.extraire(nestenn, Recherche{}); err != nil || len(p.Annonces) != 1 {
		t.Fatalf("nestenn : %v, %d annonces", err, len(p.Annonces))
	} else {
		l := p.Annonces[0]
		obtenu := attendu{l.ID, l.Type, l.Ville, l.CodePostal, l.Dept, l.Prix, l.Pieces, l.Chambres, l.Surface}
		if (obtenu != attendu{"39677382", model.Appartement, "CAEN", "14000", "14", 162000, 2, 1, 56}) {
			t.Errorf("nestenn : %+v", obtenu)
		}
		egal(t, "nestenn url", l.URL, "https://nestenn.com/appartement-2-pieces-a-vendre-a-caen-confort-et-proximite-assures-ref-39677382")
	}
	for _, c := range cas {
		p, err := agence(t, c.agence).extraire(c.html, Recherche{})
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Annonces) != len(c.att) {
			t.Errorf("%s : %d annonces, attendu %d", c.agence, len(p.Annonces), len(c.att))
			continue
		}
		for i, a := range c.att {
			l := p.Annonces[i]
			obtenu := attendu{l.ID, l.Type, l.Ville, l.CodePostal, l.Dept, l.Prix, l.Pieces, l.Chambres, l.Surface}
			if obtenu != a {
				t.Errorf("%s[%d] :\n obtenu  %+v\n attendu %+v", c.agence, i, obtenu, a)
			}
			if !strings.HasPrefix(l.URL, "https://") || l.Image == "" {
				t.Errorf("%s[%d] : url %q, image %q", c.agence, i, l.URL, l.Image)
			}
		}
	}
}

func TestAdressesDesAgences(t *testing.T) {
	d61 := dept(t, "61")
	f := agence(t, "foncia")
	egal(t, "foncia p1", f.adresse(Recherche{Dept: d61, Type: model.Maison}, 1, Requete{}), "https://fr.foncia.com/achat/orne-61/maison")
	egal(t, "foncia p2", f.adresse(Recherche{Dept: dept(t, "76"), Type: model.Appartement}, 2, Requete{}), "https://fr.foncia.com/achat/seine-maritime-76/appartement/page-2")
	k := agence(t, "kermarrec")
	egal(t, "kermarrec p1", k.adresse(Recherche{Cle: "achat"}, 1, Requete{}), "https://www.kermarrec-habitation.fr/achat/")
	egal(t, "kermarrec p3", k.adresse(Recherche{Cle: "achat"}, 3, Requete{}), "https://www.kermarrec-habitation.fr/achat/page/3/")
	g := agence(t, "giboire")
	egal(t, "giboire p4", g.adresse(Recherche{Cle: "maison"}, 4, Requete{}), "https://www.giboire.com/recherche-achat/maison/?pageNumber=4")
	egal(t, "ouestfrance p2", agence(t, "ouestfrance").adresse(Recherche{Dept: dept(t, "76"), Type: model.Maison}, 2, Requete{}),
		"https://www.ouestfrance-immo.com/acheter/maison/seine-maritime-76/?page=2")
	a := agence(t, "afedim")
	egal(t, "afedim", a.adresse(Recherche{Dept: dept(t, "14"), Type: model.Appartement}, 1, Requete{PrixMax: 135000}),
		"https://www.afedim.fr/fr/achat-immobilier/annonces/Appartement/calvados-france/ancien-True/neuf-True/1-5-pieces/surface-0-500-m2/budget-0-135000-euros/rayon-10-km/disponible-4/options-/fisctvareduite-/Resultats")
	egal(t, "nestenn", Nestenn{}.url(Recherche{CP: "14000", Rayon: 20}, Requete{PrixMax: 135000}, 2),
		"https://nestenn.com/listing?page=2&prix_max=135000&rayon=20&sort=&typeTransaction=acheter&villes%5B%5D=14000")
	// Une agence bretonne n'est pas interrogée si la Bretagne n'est pas dans les zones.
	egal(t, "kermarrec hors zone", len(k.Recherches(nil, nil)), 0)
	egal(t, "foncia : une recherche par département et par type", len(f.Recherches([]geo.Departement{d61}, []string{model.Maison, model.Appartement})), 2)
}

func TestNestennCouvreLesZones(t *testing.T) {
	argentan, _ := geo.Localiser("", "", "61", "Argentan")
	rs := Nestenn{}.RecherchesZones([]geo.Zone{{Dept: "14"}, {Dept: "61", Centre: argentan, RayonKm: 10}})
	if len(rs) < 10 || len(rs) > 80 {
		t.Fatalf("%d recherches : nombre inattendu", len(rs))
	}
	if p, ok := geo.Localiser("", rs[len(rs)-1].CP, "61", ""); !ok || geo.Distance(p, argentan) > 10 {
		t.Errorf("la dernière recherche (%s) devrait couvrir le cercle d'Argentan", rs[len(rs)-1].CP)
	}
	// Chaque commune du Calvados testée doit être à moins de 10 km d'un des codes postaux interrogés.
	var centres []geo.Point
	for _, r := range rs[:len(rs)-1] {
		p, ok := geo.Localiser("", r.CP, "14", "")
		if !ok {
			t.Fatalf("code postal %s inconnu", r.CP)
		}
		centres = append(centres, p)
	}
	for _, ville := range []string{"Caen", "Lisieux", "Bayeux", "Villers-Bocage", "Falaise", "Honfleur", "Isigny-sur-Mer", "Orbec", "Cabourg", "Pont-l'Évêque"} {
		p, ok := geo.Localiser("", "", "14", ville)
		if !ok {
			t.Fatalf("%s introuvable", ville)
		}
		proche := false
		for _, c := range centres {
			if geo.Distance(p, c) <= 20 { // rayon demandé au site
				proche = true
			}
		}
		if !proche {
			t.Errorf("%s n'est couverte par aucune recherche", ville)
		}
	}
}

func TestBienveo(t *testing.T) {
	html := `<html><body><div id="__next"></div><script id="__NEXT_DATA__" type="application/json">{"props":{"pageProps":{"defaultSearchResponse":{"hits":{"total":{"value":185},"hits":[
	{"_id":"RV569_P101","_source":{"id":"546568079","reference":"RV569_P101","title":"Maison","type":"Maison","price":"98000","description":"Maison de 4 pièces avec jardin, 3 chambres.","createdAt":"2026-11-10T20:50:32+00:00","location":{"lat":49.1455,"lon":0.2255},"data":{"surface_habitable":"82","nombre_pieces":4,"soumis_dpe":true},"mediaSupports":{"pictures":[{"url":"https://exemple.test/p.jpg"}]}}},
	{"_id":"60020914-859","_source":{"reference":"60020914-859","title":"Garage/box","type":"Stationnement","price":"6300","createdAt":"2026-08-24T20:50:32+00:00","location":{"lat":47.5,"lon":6.8},"data":{}}}]}}}},"page":"/rechercher/[[...slug]]"}</script></body></html>`
	p, err := Bienveo{}.extraire([]byte(html))
	if err != nil {
		t.Fatal(err)
	}
	egal(t, "nombre d'offres", len(p.Annonces), 2)
	l := p.Annonces[0]
	egal(t, "id", l.ID, "RV569_P101")
	egal(t, "url", l.URL, "https://www.bienveo.fr/offre/Maison/RV569_P101")
	egal(t, "type", l.Type, model.Maison)
	egal(t, "prix", l.Prix, 98000)
	egal(t, "surface", l.Surface, 82.0)
	egal(t, "pièces", l.Pieces, 4)
	egal(t, "chambres (description)", l.Chambres, 3)
	egal(t, "commune la plus proche", l.CodePostal, "14100")
	egal(t, "date", l.PublieLe.Format("2006-01-02"), "2026-11-10")
	egal(t, "garage : type non reconnu", p.Annonces[1].Type, "")
	egal(t, "url garage", p.Annonces[1].URL, "https://www.bienveo.fr/offre/Garage/box/60020914-859")
	rs := Bienveo{}.Recherches([]geo.Departement{dept(t, "14"), dept(t, "27"), dept(t, "35")}, nil)
	egal(t, "une recherche par région", len(rs), 2)
	egal(t, "région", rs[0].Cle, "normandie")
}
