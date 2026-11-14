// Package store mémorise les annonces déjà vues (PostgreSQL), pour ne jamais renvoyer
// deux fois la même sur Telegram.
package store

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"

	_ "github.com/lib/pq"

	"immo-scraper/internal/model"
)

// Statuts possibles d'une annonce en base.
const (
	Envoyee  = "envoyee"  // message Telegram envoyé
	Ecartee  = "ecartee"  // ne passe pas les filtres (motif enregistré)
	Ancienne = "ancienne" // publiée depuis plus de age_max_jours
	Initiale = "initiale" // déjà en ligne lors du tout premier passage (date inconnue) : non envoyée
	Doublon  = "doublon"  // même bien déjà envoyé via un autre site
)

type Etat struct {
	Statut      string
	Prix        int
	PremiereVue time.Time
}

type Store interface {
	// Etat renvoie ce qu'on sait de l'annonce (site, id) ; trouve=false si jamais vue.
	Etat(ctx context.Context, site, id string) (e Etat, trouve bool, err error)
	// Enregistrer crée ou met à jour l'annonce avec son statut.
	Enregistrer(ctx context.Context, l *model.Listing, statut, motif string) error
	// DejaEnvoyee indique si un bien de même empreinte a été envoyé via un AUTRE site.
	DejaEnvoyee(ctx context.Context, empreinte, site string) (bool, error)
	// Amorcee / MarquerAmorcee : une recherche est « amorcée » une fois parcourue en entier.
	Amorcee(ctx context.Context, site, cle string) (bool, error)
	MarquerAmorcee(ctx context.Context, site, cle string) error
	Close() error
}

const schema = `
CREATE TABLE IF NOT EXISTS annonces (
	site         TEXT NOT NULL,
	annonce_id   TEXT NOT NULL,
	url          TEXT NOT NULL DEFAULT '',
	titre        TEXT NOT NULL DEFAULT '',
	type_bien    TEXT NOT NULL DEFAULT '',
	ville        TEXT NOT NULL DEFAULT '',
	code_postal  TEXT NOT NULL DEFAULT '',
	prix         INTEGER NOT NULL DEFAULT 0,
	surface      DOUBLE PRECISION NOT NULL DEFAULT 0,
	pieces       INTEGER NOT NULL DEFAULT 0,
	chambres     INTEGER NOT NULL DEFAULT -1,
	empreinte    TEXT NOT NULL DEFAULT '',
	publie_le    TIMESTAMPTZ,
	statut       TEXT NOT NULL,
	motif        TEXT NOT NULL DEFAULT '',
	premiere_vue TIMESTAMPTZ NOT NULL DEFAULT now(),
	maj_le       TIMESTAMPTZ NOT NULL DEFAULT now(),
	envoyee_le   TIMESTAMPTZ,
	PRIMARY KEY (site, annonce_id)
);
CREATE INDEX IF NOT EXISTS annonces_empreinte_idx ON annonces (empreinte) WHERE statut = 'envoyee';
CREATE TABLE IF NOT EXISTS recherches (
	site       TEXT NOT NULL,
	cle        TEXT NOT NULL,
	amorcee_le TIMESTAMPTZ NOT NULL DEFAULT now(),
	PRIMARY KEY (site, cle)
);`

type Postgres struct{ db *sql.DB }

// Ouvrir se connecte (en réessayant pendant le démarrage de PostgreSQL) et crée les tables.
func Ouvrir(ctx context.Context, dsn string) (*Postgres, error) {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(8)
	var dernier error
	for i := 0; i < 30; i++ {
		if dernier = db.PingContext(ctx); dernier == nil {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	if dernier != nil {
		return nil, dernier
	}
	if _, err := db.ExecContext(ctx, schema); err != nil {
		return nil, err
	}
	return &Postgres{db: db}, nil
}

func (p *Postgres) Close() error { return p.db.Close() }

func (p *Postgres) Etat(ctx context.Context, site, id string) (Etat, bool, error) {
	var e Etat
	err := p.db.QueryRowContext(ctx, `SELECT statut, prix, premiere_vue FROM annonces WHERE site = $1 AND annonce_id = $2`, site, id).
		Scan(&e.Statut, &e.Prix, &e.PremiereVue)
	if errors.Is(err, sql.ErrNoRows) {
		return e, false, nil
	}
	return e, err == nil, err
}

func (p *Postgres) Enregistrer(ctx context.Context, l *model.Listing, statut, motif string) error {
	var publie any
	if !l.PublieLe.IsZero() {
		publie = l.PublieLe
	}
	_, err := p.db.ExecContext(ctx, `
INSERT INTO annonces (site, annonce_id, url, titre, type_bien, ville, code_postal, prix, surface, pieces, chambres, empreinte, publie_le, statut, motif, envoyee_le)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15, CASE WHEN $14 = 'envoyee' THEN now() END)
ON CONFLICT (site, annonce_id) DO UPDATE SET
	url = EXCLUDED.url, titre = EXCLUDED.titre, type_bien = EXCLUDED.type_bien, ville = EXCLUDED.ville,
	code_postal = EXCLUDED.code_postal, prix = EXCLUDED.prix, surface = EXCLUDED.surface, pieces = EXCLUDED.pieces,
	chambres = EXCLUDED.chambres, empreinte = EXCLUDED.empreinte, publie_le = EXCLUDED.publie_le,
	statut = EXCLUDED.statut, motif = EXCLUDED.motif, maj_le = now(),
	envoyee_le = COALESCE(annonces.envoyee_le, EXCLUDED.envoyee_le)`,
		l.Site, l.ID, l.URL, l.Titre, l.Type, l.Ville, l.CodePostal, l.Prix, l.Surface, l.Pieces, l.Chambres, l.Empreinte(), publie, statut, motif)
	return err
}

func (p *Postgres) DejaEnvoyee(ctx context.Context, empreinte, site string) (bool, error) {
	if empreinte == "" {
		return false, nil
	}
	var ok bool
	err := p.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM annonces WHERE empreinte = $1 AND statut = 'envoyee' AND site <> $2)`, empreinte, site).Scan(&ok)
	return ok, err
}

func (p *Postgres) Amorcee(ctx context.Context, site, cle string) (bool, error) {
	var ok bool
	err := p.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM recherches WHERE site = $1 AND cle = $2)`, site, cle).Scan(&ok)
	return ok, err
}

func (p *Postgres) MarquerAmorcee(ctx context.Context, site, cle string) error {
	_, err := p.db.ExecContext(ctx, `INSERT INTO recherches (site, cle) VALUES ($1, $2) ON CONFLICT DO NOTHING`, site, cle)
	return err
}

// Memoire : même interface, sans base (tests, -check, -dry-run sans DATABASE_URL).
type Memoire struct {
	mu         sync.Mutex
	annonces   map[string]Etat
	empreintes map[string]string
	amorcees   map[string]bool
}

func NouvelleMemoire() *Memoire {
	return &Memoire{annonces: map[string]Etat{}, empreintes: map[string]string{}, amorcees: map[string]bool{}}
}

func (m *Memoire) Close() error { return nil }

func (m *Memoire) Etat(_ context.Context, site, id string) (Etat, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.annonces[site+"|"+id]
	return e, ok, nil
}

func (m *Memoire) Enregistrer(_ context.Context, l *model.Listing, statut, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := l.Site + "|" + l.ID
	e, ok := m.annonces[k]
	if !ok {
		e.PremiereVue = time.Now()
	}
	e.Statut, e.Prix = statut, l.Prix
	m.annonces[k] = e
	if statut == Envoyee && l.Empreinte() != "" {
		if _, deja := m.empreintes[l.Empreinte()]; !deja {
			m.empreintes[l.Empreinte()] = l.Site
		}
	}
	return nil
}

func (m *Memoire) DejaEnvoyee(_ context.Context, empreinte, site string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.empreintes[empreinte]
	return ok && s != site && empreinte != "", nil
}

func (m *Memoire) Amorcee(_ context.Context, site, cle string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.amorcees[site+"|"+cle], nil
}

func (m *Memoire) MarquerAmorcee(_ context.Context, site, cle string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.amorcees[site+"|"+cle] = true
	return nil
}
