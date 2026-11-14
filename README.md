# immo-scraper

Surveille les sites d'agences immobilières (biens **à vendre** uniquement) et envoie sur
Telegram chaque nouvelle annonce qui correspond aux filtres. Go + PostgreSQL + Docker Compose.

## Lancer

```bash
cp .env.example .env          # puis remplir les 3 valeurs (voir ci-dessous)
docker compose up -d --build
docker compose logs -f scraper
```

Tester que chaque site répond depuis le VPS :

```bash
docker compose run --rm scraper -check -config /app/config/config.yaml
```

Test complet, **sans toucher à la base ni à Telegram** : lit toutes les pages de chaque
site et affiche, par site, le nombre de recherches, de pages, d'annonces trouvées, d'annonces
qui passent les filtres, les principaux motifs de rejet et quelques exemples.

```bash
docker compose run --rm scraper -test -config /app/config/config.yaml
docker compose run --rm scraper -test -site foncia,kermarrec -config /app/config/config.yaml   # seulement ces sites
```

État `OK`, `PARTIEL` (des pages en erreur), `VIDE` (aucune annonce lue), `ÉCHEC` ou
`HORS ZONE` (agence régionale dont aucun département n'est dans vos zones).

## Le fichier `.env`

Il contient les trois secrets. Il n'est jamais envoyé dans Git (`.gitignore`).

```bash
TELEGRAM_BOT_TOKEN=123456789:AAxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx
TELEGRAM_CHAT_ID=987654321
POSTGRES_PASSWORD=UnMotDePasseLong2026
```

| Variable | À quoi elle sert | Comment l'obtenir |
|---|---|---|
| `TELEGRAM_BOT_TOKEN` | Jeton du bot qui envoie les annonces | Dans Telegram, écrire à **@BotFather**, envoyer `/newbot`, suivre les questions, copier le jeton |
| `TELEGRAM_CHAT_ID` | La conversation qui reçoit les annonces | Envoyer un message à votre bot, ouvrir `https://api.telegram.org/bot<JETON>/getUpdates` dans un navigateur, lire `"chat":{"id": ...}` |
| `POSTGRES_PASSWORD` | Mot de passe de la base | Au choix. Lettres et chiffres uniquement (il est placé dans une adresse) |

- Pour recevoir dans un **groupe** : ajouter le bot au groupe, y écrire un message, puis même
  méthode ; l'identifiant d'un groupe est négatif (ex. `-1001234567890`).
- Au démarrage le bot envoie « immo-scraper démarré ». Si rien n'arrive, le jeton ou
  l'identifiant est faux : l'erreur est dans `docker compose logs scraper`.
- Après une modification de `.env` : `docker compose up -d` pour l'appliquer.
- L'adresse de la base (`DATABASE_URL`) est construite par `docker-compose.yml`, rien à faire.

## Le fichier `config/config.yaml`

Il est relu automatiquement dans les 10 secondes, **sans redémarrage**. S'il contient une
erreur (valeur invalide, nom de champ mal écrit), l'ancienne configuration reste active et
l'erreur apparaît dans les logs.

### Réglages généraux

| Champ | Défaut | Rôle |
|---|---|---|
| `intervalle` | `60s` | Délai entre deux passages sur un même site |
| `pause_entre_requetes` | `2s` | Attente entre deux pages d'un même site |
| `dedoublonnage_entre_sites` | `true` | `true` : ne pas renvoyer un bien déjà envoyé via un autre site. Réglé sur `false` dans le fichier fourni |

### Filtres principaux

```yaml
filtres:
  types: [maison, appartement]
  prix_min: 0
  prix_max: 135000
  surface_min: 50
  surface_max: 0
  pieces_min: 3
  chambres_min: 2
  age_max_jours: 7
```

| Champ | Rôle |
|---|---|
| `types` | `maison`, `appartement`, ou les deux |
| `prix_min` / `prix_max` | Budget en euros. `prix_max` est obligatoire |
| `surface_min` / `surface_max` | Surface habitable en m². `0` pour `surface_max` = pas de maximum |
| `pieces_min` | Nombre de pièces minimum |
| `chambres_min` | Nombre de chambres minimum |
| `age_max_jours` | Âge maximum de l'annonce |

Quand un site n'indique pas une information :

- prix absent (« nous consulter ») : l'annonce est **écartée** ;
- surface, pièces ou chambres absentes : l'annonce est **envoyée** avec la ligne
  « ⚠️ À vérifier : … ».

### Zones

```yaml
zones:
  - departement: "14"                                    # tout le Calvados
  - {departement: "61", ville: Argentan, rayon_km: 40}   # 40 km autour d'Argentan
```

- `departement` seul : tout le département. Mettre le numéro entre guillemets.
- Avec `ville` et `rayon_km` : un cercle autour de la ville, limité à ce département.
- `ville` est le nom officiel de la commune ; si elle est introuvable, l'erreur le dit dans les logs.
- Une annonce est retenue dès qu'elle est dans **une** des zones.

### Sites

```yaml
sites:
  century21: {actif: true}
  orpi:      {actif: false}             # désactiver un site
  lfi:       {actif: true, intervalle: 10m, pause: 5s, max_pages: 100}
```

| Champ | Défaut | Rôle |
|---|---|---|
| `actif` | `true` | `false` pour ne plus interroger le site |
| `intervalle` | celui du haut du fichier | Cadence propre à ce site |
| `pause` | `pause_entre_requetes` | Attente entre deux pages de ce site |
| `max_pages` | `300` | Nombre maximum de pages lues par recherche |

### Exemples de modifications

- Monter le budget à 150 000 € : `prix_max: 150000`.
- Chercher aussi des 2 pièces : `pieces_min: 2` et `chambres_min: 1`.
- Ajouter toute l'Ille-et-Vilaine : ajouter la ligne `- departement: "35"` dans `zones`.

## Sites scrapés

- Afedim
- Bien'ici
- Bienveo
- Century 21
- Crédit Agricole Immobilier
- FNAIM
- Foncia
- Giboire
- Guenno Immobilier
- Kermarrec Habitation
- La Française Immobilière
- Laforêt
- Nestenn
- Notaires (immobilier.notaires.fr)
- Orpi
- Ouest-France Immo
- Pigeault Immobilier
- Square Habitat

## Fonctionnement

- Chaque site est relu toutes les 60 secondes, **toutes pages comprises** (un site de
  plusieurs dizaines de pages met plus d'une minute : il repart dès qu'il a fini).
- Seules les annonces de moins de 7 jours sont envoyées. Quand le site ne donne pas de date,
  le premier passage mémorise l'existant sans rien envoyer ; seules les nouveautés partent ensuite.
- Une annonce n'est jamais envoyée deux fois : la base retient l'identifiant de chaque
  annonce sur son site. Avec `dedoublonnage_entre_sites: true`, un même bien vu sur deux sites
  n'est envoyé qu'une fois.
- Les agences bretonnes (Giboire, Guenno, Kermarrec, etc.) ne sont interrogées que si un
  département breton figure dans les zones.

## Commandes utiles

```bash
docker compose restart scraper
docker compose down            # arrêter (base conservée) ; ajouter -v pour effacer la base
docker compose exec postgres psql -U immo -c \
  "select envoyee_le, site, ville, prix, url from annonces where statut='envoyee' order by 1 desc limit 20;"
```

Ajouter une agence : quelques lignes dans `internal/sites/agences.go` (adresse des pages de
liste et forme de l'URL d'une annonce), puis une ligne dans `config.yaml`.
