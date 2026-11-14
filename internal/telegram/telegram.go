// Package telegram met en forme une annonce et l'envoie via l'API Bot de Telegram.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"immo-scraper/internal/model"
)

// Notifieur : destination des annonces retenues.
type Notifieur interface {
	Envoyer(ctx context.Context, l *model.Listing, aVerifier []string) error
	Message(ctx context.Context, texte string) error
}

func milliers(n int) string {
	s := fmt.Sprint(n)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteString(" ")
		}
		b.WriteRune(c)
	}
	return b.String()
}

func tronquer(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:max-1])) + "…"
}

// Formater construit le message (HTML Telegram). maxDesc borne la description.
func Formater(l *model.Listing, aVerifier []string, maxDesc int) string {
	e := html.EscapeString
	var b strings.Builder
	icone, typ := "🏠", "Maison"
	if l.Type == model.Appartement {
		icone, typ = "🏢", "Appartement"
	}
	titre := typ
	if l.Pieces > 0 {
		titre += fmt.Sprintf(" %d pièces", l.Pieces)
	}
	if l.Surface > 0 {
		titre += fmt.Sprintf(" · %.0f m²", l.Surface)
	}
	fmt.Fprintf(&b, "%s <b>%s</b>\n", icone, e(titre))

	lieu := l.Ville
	if l.CodePostal != "" {
		lieu += " (" + l.CodePostal + ")"
	} else if l.Dept != "" {
		lieu += " (" + l.Dept + ")"
	}
	fmt.Fprintf(&b, "📍 %s\n", e(model.Propre(lieu)))

	prix := milliers(l.Prix) + " €"
	if l.Surface > 0 {
		prix += fmt.Sprintf(" (%s €/m²)", milliers(int(float64(l.Prix)/l.Surface+0.5)))
	}
	fmt.Fprintf(&b, "💶 <b>%s</b>\n", prix)

	var details []string
	if l.Chambres >= 0 {
		details = append(details, fmt.Sprintf("%d chambre(s)", l.Chambres))
	}
	if l.DPE != "" {
		details = append(details, "DPE "+l.DPE)
	}
	if l.Type == model.Appartement && l.Etage == 0 {
		details = append(details, "rez-de-chaussée")
	}
	if l.Jardin == model.Oui {
		details = append(details, "jardin")
	}
	if l.Terrasse == model.Oui {
		details = append(details, "terrasse")
	}
	if len(details) > 0 {
		fmt.Fprintf(&b, "🛏 %s\n", e(strings.Join(details, " · ")))
	}
	if !l.PublieLe.IsZero() {
		fmt.Fprintf(&b, "🕒 Publiée le %s\n", l.PublieLe.Local().Format("02/01/2006"))
	}
	if d := model.Propre(l.Description); d != "" && maxDesc > 0 {
		fmt.Fprintf(&b, "\n%s\n", e(tronquer(d, maxDesc)))
	}
	if len(aVerifier) > 0 {
		fmt.Fprintf(&b, "\n⚠️ À vérifier : %s\n", e(strings.Join(aVerifier, ", ")))
	}
	fmt.Fprintf(&b, "\n🔗 <a href=\"%s\">Voir l'annonce</a> — %s", e(l.URL), e(l.SiteLabel))
	return b.String()
}

// Telegram envoie les messages au chat configuré.
type Telegram struct {
	Token, Chat string
	API         string // surchargé dans les tests
	http        *http.Client

	mu      sync.Mutex
	dernier time.Time
}

func Nouveau(token, chat string) *Telegram {
	return &Telegram{Token: token, Chat: chat, API: "https://api.telegram.org", http: &http.Client{Timeout: 30 * time.Second}}
}

type reponse struct {
	OK          bool   `json:"ok"`
	Description string `json:"description"`
	Parameters  struct {
		RetryAfter int `json:"retry_after"`
	} `json:"parameters"`
}

func (t *Telegram) appeler(ctx context.Context, methode string, corps map[string]any) error {
	// Telegram limite à environ 1 message/seconde par chat : on espace les envois.
	t.mu.Lock()
	if d := time.Until(t.dernier.Add(1200 * time.Millisecond)); d > 0 {
		select {
		case <-time.After(d):
		case <-ctx.Done():
			t.mu.Unlock()
			return ctx.Err()
		}
	}
	t.dernier = time.Now()
	t.mu.Unlock()

	corps["chat_id"] = t.Chat
	b, _ := json.Marshal(corps)
	for essai := 0; ; essai++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/bot%s/%s", t.API, t.Token, methode), bytes.NewReader(b))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := t.http.Do(req)
		if err != nil {
			// Ne jamais laisser le jeton apparaître dans les journaux.
			return fmt.Errorf("telegram %s : %s", methode, strings.ReplaceAll(err.Error(), t.Token, "***"))
		}
		var r reponse
		json.NewDecoder(resp.Body).Decode(&r)
		resp.Body.Close()
		if r.OK {
			return nil
		}
		if resp.StatusCode == http.StatusTooManyRequests && essai < 2 {
			attente := time.Duration(r.Parameters.RetryAfter+1) * time.Second
			select {
			case <-time.After(attente):
				continue
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return fmt.Errorf("telegram %s : HTTP %d %s", methode, resp.StatusCode, r.Description)
	}
}

func (t *Telegram) Message(ctx context.Context, texte string) error {
	return t.appeler(ctx, "sendMessage", map[string]any{"text": texte, "parse_mode": "HTML", "disable_web_page_preview": true})
}

// Envoyer : photo + légende si l'annonce a une image, sinon (ou si Telegram refuse l'image) texte seul.
func (t *Telegram) Envoyer(ctx context.Context, l *model.Listing, aVerifier []string) error {
	if l.Image != "" {
		legende := Formater(l, aVerifier, 350)
		if utf8.RuneCountInString(legende) <= 1024 { // limite Telegram pour une légende
			if err := t.appeler(ctx, "sendPhoto", map[string]any{"photo": l.Image, "caption": legende, "parse_mode": "HTML"}); err == nil {
				return nil
			} else if ctx.Err() != nil {
				return err
			}
		}
	}
	return t.appeler(ctx, "sendMessage", map[string]any{"text": Formater(l, aVerifier, 600), "parse_mode": "HTML"})
}

// Console affiche les messages au lieu de les envoyer (-dry-run).
type Console struct{}

func (Console) Envoyer(_ context.Context, l *model.Listing, aVerifier []string) error {
	fmt.Printf("\n----- [dry-run] message Telegram -----\n%s\n", Formater(l, aVerifier, 600))
	return nil
}

func (Console) Message(_ context.Context, texte string) error {
	fmt.Printf("\n----- [dry-run] %s\n", texte)
	return nil
}
