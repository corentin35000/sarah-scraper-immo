package telegram

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"immo-scraper/internal/model"
)

func annonce() *model.Listing {
	l := model.Nouveau("century21", "Century 21")
	l.ID, l.Type, l.Ville, l.CodePostal = "17096623409", model.Maison, "Gouffern en Auge", "61310"
	l.Prix, l.Surface, l.Pieces, l.Chambres = 129900, 83, 5, 3
	l.DPE, l.Jardin = "E", model.Oui
	l.Description = "Maison <rénovée> & lumineuse. " + strings.Repeat("Très belle maison. ", 60)
	l.URL = "https://www.century21.fr/trouver_logement/detail/17096623409/?a=1&b=2"
	l.PublieLe = time.Date(2026, 11, 12, 10, 0, 0, 0, time.UTC)
	return &l
}

func TestFormater(t *testing.T) {
	msg := Formater(annonce(), []string{"rez-de-chaussée"}, 350)
	for _, attendu := range []string{
		"<b>Maison 5 pièces · 83 m²</b>", "Gouffern en Auge (61310)", "129 900 €", "1 565 €/m²",
		"3 chambre(s) · DPE E · jardin", "Publiée le 12/11/2026", "Maison &lt;rénovée&gt; &amp; lumineuse.",
		"À vérifier : rez-de-chaussée", `<a href="https://www.century21.fr/trouver_logement/detail/17096623409/?a=1&amp;b=2">Voir l'annonce</a> — Century 21`,
	} {
		if !strings.Contains(msg, attendu) {
			t.Errorf("message sans %q :\n%s", attendu, msg)
		}
	}
	if n := len([]rune(msg)); n > 1024 {
		t.Errorf("légende de %d caractères : dépasse la limite Telegram de 1024", n)
	}
}

func TestEnvoi(t *testing.T) {
	var appels []string
	photoRefusee, limite := false, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var corps map[string]any
		json.NewDecoder(r.Body).Decode(&corps)
		methode := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		appels = append(appels, methode)
		if !strings.HasPrefix(r.URL.Path, "/botJETON/") || corps["chat_id"] != "42" {
			t.Errorf("requête inattendue : %s %v", r.URL.Path, corps["chat_id"])
		}
		switch {
		case limite > 0:
			limite--
			w.WriteHeader(429)
			w.Write([]byte(`{"ok":false,"description":"Too Many Requests","parameters":{"retry_after":0}}`))
		case methode == "sendPhoto" && photoRefusee:
			w.WriteHeader(400)
			w.Write([]byte(`{"ok":false,"description":"Bad Request: failed to get HTTP URL content"}`))
		default:
			w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer srv.Close()
	tg := Nouveau("JETON", "42")
	tg.API = srv.URL
	ctx := context.Background()

	l := annonce()
	l.Image = "https://exemple.test/photo.jpg"
	if err := tg.Envoyer(ctx, l, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Join(appels, ",") != "sendPhoto" {
		t.Errorf("avec image : %v", appels)
	}

	appels, photoRefusee = nil, true
	if err := tg.Envoyer(ctx, l, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Join(appels, ",") != "sendPhoto,sendMessage" {
		t.Errorf("image refusée -> repli sur le texte : %v", appels)
	}

	appels, limite = nil, 1
	l.Image = ""
	if err := tg.Envoyer(ctx, l, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Join(appels, ",") != "sendMessage,sendMessage" {
		t.Errorf("429 -> nouvel essai : %v", appels)
	}
}
