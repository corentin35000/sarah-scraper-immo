// Package config lit config.yaml (filtres, zones, sites) et les variables d'environnement.
package config

import (
	"fmt"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Duree accepte "60s", "10m", "1h" dans le YAML.
type Duree time.Duration

func (d *Duree) UnmarshalYAML(n *yaml.Node) error {
	v, err := time.ParseDuration(strings.TrimSpace(n.Value))
	if err != nil {
		return fmt.Errorf("ligne %d : durée invalide %q (exemples : 60s, 10m)", n.Line, n.Value)
	}
	*d = Duree(v)
	return nil
}

func (d Duree) D() time.Duration { return time.Duration(d) }

type Filtres struct {
	Types       []string `yaml:"types"`
	PrixMin     int      `yaml:"prix_min"`
	PrixMax     int      `yaml:"prix_max"`
	SurfaceMin  float64  `yaml:"surface_min"`
	SurfaceMax  float64  `yaml:"surface_max"`
	PiecesMin   int      `yaml:"pieces_min"`
	ChambresMin int      `yaml:"chambres_min"`
	AgeMaxJours int      `yaml:"age_max_jours"`
}

// Zone : soit un département entier (departement seul), soit un cercle autour d'une ville.
type Zone struct {
	Departement string  `yaml:"departement"`
	Ville       string  `yaml:"ville"`
	RayonKm     float64 `yaml:"rayon_km"`
}

type Site struct {
	Actif      *bool `yaml:"actif"`
	Intervalle Duree `yaml:"intervalle"`
	Pause      Duree `yaml:"pause"`
	MaxPages   int   `yaml:"max_pages"`
}

type Config struct {
	Intervalle    Duree           `yaml:"intervalle"`
	Pause         Duree           `yaml:"pause_entre_requetes"`
	UserAgent     string          `yaml:"user_agent"`
	DedoublonSite bool            `yaml:"dedoublonnage_entre_sites"`
	Filtres       Filtres         `yaml:"filtres"`
	Zones         []Zone          `yaml:"zones"`
	Sites         map[string]Site `yaml:"sites"`
}

// Env : secrets et connexions, fournis par l'environnement (fichier .env avec Docker Compose).
type Env struct {
	TelegramToken string
	TelegramChat  string
	DatabaseURL   string
}

func LireEnv() Env {
	return Env{
		TelegramToken: strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN")),
		TelegramChat:  strings.TrimSpace(os.Getenv("TELEGRAM_CHAT_ID")),
		DatabaseURL:   strings.TrimSpace(os.Getenv("DATABASE_URL")),
	}
}

// Charger lit et valide le fichier de configuration.
func Charger(chemin string) (*Config, error) {
	b, err := os.ReadFile(chemin)
	if err != nil {
		return nil, err
	}
	c := &Config{DedoublonSite: true}
	dec := yaml.NewDecoder(strings.NewReader(string(b)))
	dec.KnownFields(true) // une faute de frappe dans un nom de champ doit être signalée, pas ignorée
	if err := dec.Decode(c); err != nil {
		return nil, fmt.Errorf("%s : %w", chemin, err)
	}
	if c.Intervalle <= 0 {
		c.Intervalle = Duree(60 * time.Second)
	}
	if c.Pause <= 0 {
		c.Pause = Duree(2 * time.Second)
	}
	if c.UserAgent == "" {
		c.UserAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36"
	}
	f := &c.Filtres
	if len(f.Types) == 0 {
		f.Types = []string{"maison", "appartement"}
	}
	for i, t := range f.Types {
		f.Types[i] = strings.ToLower(strings.TrimSpace(t))
		if f.Types[i] != "maison" && f.Types[i] != "appartement" {
			return nil, fmt.Errorf("filtres.types : %q inconnu (valeurs possibles : maison, appartement)", t)
		}
	}
	if f.PrixMax <= 0 {
		return nil, fmt.Errorf("filtres.prix_max est obligatoire")
	}
	if f.AgeMaxJours <= 0 {
		f.AgeMaxJours = 7
	}
	if len(c.Zones) == 0 {
		return nil, fmt.Errorf("zones : indiquer au moins une zone")
	}
	for i, z := range c.Zones {
		if z.Departement == "" {
			return nil, fmt.Errorf("zones[%d] : le champ departement est obligatoire", i)
		}
		if z.Ville != "" && z.RayonKm <= 0 {
			return nil, fmt.Errorf("zones[%d] (%s) : rayon_km doit être > 0", i, z.Ville)
		}
		if z.Ville == "" && z.RayonKm > 0 {
			return nil, fmt.Errorf("zones[%d] : rayon_km sans ville", i)
		}
	}
	return c, nil
}

// SiteActif : un site absent de la config est actif par défaut.
func (c *Config) SiteActif(nom string) bool {
	s, ok := c.Sites[nom]
	return !ok || s.Actif == nil || *s.Actif
}
