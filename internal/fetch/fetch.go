// Package fetch : client HTTP poli (pause minimale entre deux requêtes, délai maximal, taille bornée).
package fetch

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

type Client struct {
	http      *http.Client
	userAgent string
	pause     time.Duration

	mu      sync.Mutex
	dernier time.Time
}

func Nouveau(userAgent string, pause time.Duration) *Client {
	return &Client{http: &http.Client{Timeout: 30 * time.Second}, userAgent: userAgent, pause: pause}
}

// attendre garantit qu'au moins `pause` sépare deux requêtes de ce client (un client par site).
func (c *Client) attendre(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if d := time.Until(c.dernier.Add(c.pause)); d > 0 {
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	c.dernier = time.Now()
	return nil
}

// ErreurHTTP : réponse reçue mais avec un statut d'erreur (403, 404, 429, 5xx...).
type ErreurHTTP struct {
	Statut int
	URL    string
}

func (e *ErreurHTTP) Error() string { return fmt.Sprintf("HTTP %d sur %s", e.Statut, e.URL) }

// Get télécharge une page. entetes : paires clé/valeur supplémentaires.
func (c *Client) Get(ctx context.Context, url string, entetes ...string) ([]byte, error) {
	if err := c.attendre(ctx); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "fr-FR,fr;q=0.9")
	for i := 0; i+1 < len(entetes); i += 2 {
		req.Header.Set(entetes[i], entetes[i+1])
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return nil, &ErreurHTTP{Statut: resp.StatusCode, URL: url}
	}
	return io.ReadAll(io.LimitReader(resp.Body, 16<<20))
}
