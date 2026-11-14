package sites

import (
	"os"
	"testing"

	"immo-scraper/internal/geo"
	"immo-scraper/internal/model"
)

func lire(t *testing.T, nom string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + nom)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func dept(t *testing.T, code string) geo.Departement {
	t.Helper()
	d, ok := geo.Dept(code)
	if !ok {
		t.Fatalf("département %s inconnu", code)
	}
	return d
}

func egal[T comparable](t *testing.T, quoi string, obtenu, attendu T) {
	t.Helper()
	if obtenu != attendu {
		t.Errorf("%s : obtenu %v, attendu %v", quoi, obtenu, attendu)
	}
}

func TestCentury21(t *testing.T) {
	s := Century21{}
	r := Recherche{Cle: "61|maison", Dept: dept(t, "61"), Type: model.Maison}
	egal(t, "url", s.url(r, 1), "https://www.century21.fr/annonces/achat-maison/d-61_orne/")
	egal(t, "url page 3", s.url(Recherche{Dept: dept(t, "76"), Type: model.Appartement}, 3),
		"https://www.century21.fr/annonces/achat-appartement/d-76_seine_maritime/page-3/")
	p, err := s.extraire(lire(t, "century21.html"), r, 1)
	if err != nil {
		t.Fatal(err)
	}
	egal(t, "nombre d'annonces", len(p.Annonces), 2)
	egal(t, "page suivante", p.Suivante, true)
	l := p.Annonces[0]
	egal(t, "id", l.ID, "17096623409")
	egal(t, "url", l.URL, "https://www.century21.fr/trouver_logement/detail/17096623409/")
	egal(t, "ville", l.Ville, "GOUFFERN EN AUGE")
	egal(t, "dept", l.Dept, "61")
	egal(t, "type", l.Type, model.Maison)
	egal(t, "prix", l.Prix, 129900)
	egal(t, "surface", l.Surface, 83.0)
	egal(t, "pièces", l.Pieces, 5)
	egal(t, "chambres inconnues", l.Chambres, -1)
	egal(t, "image", l.Image, "https://www.century21.fr/imagesBien/s3/202/3662/c21_202_3662_13252_8_9C25009E-1CCC-46D2-9E72-3F947DF58D54.jpg")
	egal(t, "2e surface décimale", p.Annonces[1].Surface, 75.12)
	egal(t, "2e ville", p.Annonces[1].Ville, "SAI")
	egal(t, "2e prix", p.Annonces[1].Prix, 146400)

	// Dernière page : plus de lien vers la page suivante.
	p, _ = s.extraire(lire(t, "century21.html"), r, 3)
	egal(t, "pas de page 4", p.Suivante, false)

	if err := s.extraireDetail(lire(t, "century21_detail.html"), &l); err != nil {
		t.Fatal(err)
	}
	egal(t, "détail chambres", l.Chambres, 3)
	egal(t, "détail DPE", l.DPE, "E")
	egal(t, "détail jardin", l.Jardin, model.Oui)
}

func TestLaforet(t *testing.T) {
	s := Laforet{}
	p, err := s.extraire(lire(t, "laforet.html"), Recherche{Dept: dept(t, "61"), Type: model.Maison}, 1)
	if err != nil {
		t.Fatal(err)
	}
	egal(t, "nombre d'annonces", len(p.Annonces), 2)
	egal(t, "page suivante", p.Suivante, true)
	l := p.Annonces[0]
	egal(t, "id", l.ID, "52989238")
	egal(t, "url", l.URL, "https://www.laforet.com/agence-immobiliere/flers/acheter/la-selle-la-forge/maison-5-pieces-52989238")
	egal(t, "ville", l.Ville, "LA SELLE LA FORGE")
	egal(t, "cp", l.CodePostal, "61100")
	egal(t, "dept", l.Dept, "61")
	egal(t, "type", l.Type, model.Maison)
	egal(t, "prix", l.Prix, 103100)
	egal(t, "surface", l.Surface, 68.0)
	egal(t, "pièces", l.Pieces, 5)
	egal(t, "chambres", l.Chambres, 3)
	if l.Image == "" {
		t.Error("image absente")
	}
	if err := s.extraireDetail(lire(t, "laforet_detail.html"), &l); err != nil {
		t.Fatal(err)
	}
	egal(t, "détail DPE (mention « excessive » = F ou G)", l.DPE, "F")
	egal(t, "détail jardin", l.Jardin, model.Oui)
	egal(t, "le texte RGPD hors description ne compte pas", l.Terrasse, model.Inconnu)
}

func TestFnaim(t *testing.T) {
	s := Fnaim{}
	u := s.url(Recherche{Dept: dept(t, "14")}, Requete{PrixMax: 135000, PiecesMin: 3}, 2)
	for _, morceau := range []string{"TYPE%5B%5D=1", "TYPE%5B%5D=2", "PRIX_MAX=135000", "NB_PIECES%5B%5D=3", "ip=2", "%22id%22%3A%2214%22"} {
		if !contientTexte(u, morceau) {
			t.Errorf("url sans %q : %s", morceau, u)
		}
	}
	p, err := s.extraire(lire(t, "fnaim.html"))
	if err != nil {
		t.Fatal(err)
	}
	egal(t, "nombre d'annonces (le bloc actualité est ignoré)", len(p.Annonces), 2)
	egal(t, "page suivante", p.Suivante, true)
	l := p.Annonces[0]
	egal(t, "id", l.ID, "53153018")
	egal(t, "url", l.URL, "https://www.fnaim.fr/annonce-immobiliere/53153018/17-acheter-maison-feuguerolles-bully-14320.htm")
	egal(t, "type", l.Type, model.Maison)
	egal(t, "ville", l.Ville, "FEUGUEROLLES BULLY")
	egal(t, "cp", l.CodePostal, "14320")
	egal(t, "prix", l.Prix, 128000)
	egal(t, "surface", l.Surface, 90.0)
	egal(t, "pièces", l.Pieces, 5)
	egal(t, "chambres", l.Chambres, 3)
	egal(t, "jardin", l.Jardin, model.Oui)
	egal(t, "terrasse", l.Terrasse, model.Inconnu)
	egal(t, "prix « nous consulter » = inconnu", p.Annonces[1].Prix, 0)
	egal(t, "2e ville", p.Annonces[1].Ville, "ST CONTEST")
}

func contientTexte(s, sous string) bool {
	for i := 0; i+len(sous) <= len(s); i++ {
		if s[i:i+len(sous)] == sous {
			return true
		}
	}
	return false
}

func TestOrpi(t *testing.T) {
	p, err := Orpi{}.extraire(lire(t, "orpi.html"))
	if err != nil {
		t.Fatal(err)
	}
	egal(t, "nombre d'annonces", len(p.Annonces), 2)
	l := p.Annonces[0]
	egal(t, "id", l.ID, "1301881")
	egal(t, "url", l.URL, "https://www.orpi.com/annonce-vente-maison-t4-notre-dame-d-estrees-14340-89dad3e9-40d3-455a-803b-20daa9f30827/")
	egal(t, "cp tiré du slug", l.CodePostal, "14340")
	egal(t, "dept", l.Dept, "14")
	egal(t, "prix", l.Prix, 114000)
	egal(t, "surface", l.Surface, 84.68)
	egal(t, "chambres (étiquette)", l.Chambres, 3)
	egal(t, "jardin (étiquette)", l.Jardin, model.Oui)
	egal(t, "terrasse (étiquette)", l.Terrasse, model.Oui)
	egal(t, "date", l.PublieLe.Format("2006-01-02"), "2026-03-04")
	egal(t, "étage appartement", p.Annonces[1].Etage, 2)
	egal(t, "chambres appartement", p.Annonces[1].Chambres, 1)
	if _, err := (Orpi{}).extraire([]byte("<html><body>page de blocage</body></html>")); err == nil {
		t.Error("une page sans data-result doit produire une erreur")
	}
}

func TestSquareHabitat(t *testing.T) {
	p, err := SquareHabitat{}.extraire(lire(t, "squarehabitat.html"), Recherche{Dept: dept(t, "14"), Type: model.Maison})
	if err != nil {
		t.Fatal(err)
	}
	egal(t, "nombre d'annonces (programme neuf ignoré)", len(p.Annonces), 1)
	egal(t, "page suivante", p.Suivante, true)
	l := p.Annonces[0]
	egal(t, "id", l.ID, "99944064-f1da-4ed0-9d56-8becd2f677ef")
	egal(t, "url", l.URL, "https://www.squarehabitat.fr/square-habitat-normandie/annonces/biens/achat-ancien/maison/saint-pierre-du-bu/99944064-f1da-4ed0-9d56-8becd2f677ef")
	egal(t, "prix", l.Prix, 89900)
	egal(t, "chambres", l.Chambres, 2)
	egal(t, "cp", l.CodePostal, "14700")
	egal(t, "jardin (terrain)", l.Jardin, model.Oui)
	egal(t, "image", l.Image, "https://www.squarehabitat.fr/medias/biens/m/bde709ed-db07-4cc9-a8e8-7ef1b581c666.webp")
	egal(t, "date", l.PublieLe.Format("2006-01-02"), "2026-10-27")
}

func TestNotaires(t *testing.T) {
	s := Notaires{}
	egal(t, "url", s.url(Recherche{Dept: dept(t, "14")}, Requete{PrixMax: 135000, SurfaceMin: 50, PiecesMin: 3}, 2),
		"https://www.immobilier.notaires.fr/pub-services/inotr-www-annonces/v1/annonces?departements=14&nbPiecesMin=3&offset=30&page=2&parPage=30&perimetre=0&prixMax=135000&surfaceMin=50&typeBiens=MAI%2CAPP&typeTransactions=VENTE")
	p, err := s.extraire(lire(t, "notaires.json"))
	if err != nil {
		t.Fatal(err)
	}
	egal(t, "nombre d'annonces", len(p.Annonces), 1)
	egal(t, "page suivante", p.Suivante, true)
	l := p.Annonces[0]
	egal(t, "id", l.ID, "2051064")
	egal(t, "url", l.URL, "https://www.immobilier.notaires.fr/fr/annonce-immo/vente/maison/la-hoguette-14/2051064")
	egal(t, "type", l.Type, model.Maison)
	egal(t, "insee", l.Insee, "14332")
	egal(t, "prix", l.Prix, 116750)
	egal(t, "chambres", l.Chambres, 3)
	egal(t, "date", l.PublieLe.Format("2006-01-02"), "2026-07-31")
}

func TestBienici(t *testing.T) {
	p, err := Bienici{}.extraire(lire(t, "bienici.json"))
	if err != nil {
		t.Fatal(err)
	}
	egal(t, "nombre d'annonces", len(p.Annonces), 3)
	egal(t, "page suivante", p.Suivante, true)
	l := p.Annonces[0]
	egal(t, "id", l.ID, "iad-france-2159490")
	egal(t, "url", l.URL, "https://www.bienici.com/annonce/iad-france-2159490")
	egal(t, "type", l.Type, model.Maison)
	egal(t, "prix", l.Prix, 125000)
	egal(t, "chambres", l.Chambres, 1)
	egal(t, "DPE", l.DPE, "G")
	egal(t, "jardin", l.Jardin, model.Oui)
	egal(t, "terrasse false = inconnu", l.Terrasse, model.Inconnu)
	egal(t, "date", l.PublieLe.Format("2006-01-02"), "2026-11-13")
	a := p.Annonces[1]
	egal(t, "appartement", a.Type, model.Appartement)
	egal(t, "rez-de-chaussée", a.Etage, 0)
	egal(t, "terrasse", a.Terrasse, model.Oui)
	egal(t, "programme neuf : prix inconnu", p.Annonces[2].Prix, 0)
	egal(t, "programme neuf : type inconnu", p.Annonces[2].Type, "")
}

func TestTousLesSitesOntUnNomUnique(t *testing.T) {
	vus := map[string]bool{}
	for _, s := range Tous() {
		if vus[s.Nom()] {
			t.Errorf("nom en double : %s", s.Nom())
		}
		vus[s.Nom()] = true
		rs := s.Recherches([]geo.Departement{dept(t, "14"), dept(t, "35")}, []string{model.Maison, model.Appartement})
		if pz, ok := s.(ParZones); ok {
			rs = pz.RecherchesZones([]geo.Zone{{Dept: "27"}})
		}
		if len(rs) == 0 {
			t.Errorf("%s : aucune recherche", s.Nom())
		}
	}
}
