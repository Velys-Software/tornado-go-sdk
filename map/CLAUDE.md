# Carte des concepts — tornado-go-sdk

Une ligne par concept du SDK Go de l'API publique TornadoAPI. Tous les SDK partagent ces concepts ; seuls les fichiers changent. Petit dépôt : la carte tient en deux fichiers, sans dossier de
fiches. Le code reste la référence ; chaque ligne cite `chemin:ligne`. L'entrée du
dépôt reste [README.md](../README.md).

## Selon la question

| Question | Aller à |
|---|---|
| Qu'est-ce que X ? | la ligne ci-dessous, puis la source citée |
| Ce nom désigne deux choses ? Quel chemin est encore actif ? | [CONTEXT.md](CONTEXT.md) |
| Que touche un changement de X ? | la source citée et ses appelants ; si la question revient, écrire une fiche (voir Règles) |

## Concepts

Relevés sur `main` le 2026-12-05. Univers : `live` actif, `leftover` résiduel, `ghost` non branché.

| Concept | Ce que c'est | Univers | Source |
|---|---|---|---|
| client | Point d'entrée : clé API, URL de base, délais | live | `client.go:44`, `:100` |
| client-options | Options de construction (URL, délai, nouvelles tentatives) | live | `client.go:62`, `:82`, `:92` |
| create-job | Création d'un job et ses options (format, résolution, découpe, live, destination) | live | `jobs.go:25`, `models.go:141` |
| job | Job renvoyé par l'API, avec son statut et ses fichiers | live | `models.go:301`, `jobs.go:38` |
| job-status | Statuts d'un job et statuts terminaux | live | `models.go:10` |
| wait | Attente d'un job ou d'un lot jusqu'à un statut terminal | live | `jobs.go:147`, `:175`, `batch.go:82` |
| bulk | Création de plusieurs jobs en une requête | live | `batch.go:15`, `models.go:475` |
| batch | Lot : lecture, renommage, démarrage | live | `batch.go:31`, `:45`, `:65`, `models.go:529` |
| metadata | Métadonnées d'une URL, Short YouTube, vidéo d'émission Spotify | live | `metadata.go:15`, `:28`, `:42` |
| usage | Consommation du compte | live | `metadata.go:55`, `models.go:616` |
| storage | Destination de stockage portée par le job ou par le compte | live | `models.go:80`, `:100` |
| errors | Hiérarchie des erreurs par statut HTTP | live | `errors.go:41`, `:85` |
| retry | Nouvelles tentatives sur 429 et 5xx | live | `client.go:82`, `:92` |
| secret | Clé masquée dans les journaux et l'affichage | live | `client.go:141` |
| webhook | Vérification et lecture des webhooks | live | `webhook.go:39`, `:122`, `:252`, `:293` |

## Règles

- Quand un concept demande plus qu'une ligne, créer `objects/<slug>.md` à partir du
  modèle de TornadoAPI (`internal-docs/map/_templates/object.md`) et lier la ligne.
- Ce fichier est la source ; `AGENTS.md` en est la copie générée par
  `python3 ../TornadoAPI/scripts/sync_map_entry.py --map-dir map`
  (depuis la racine du dépôt). Ne jamais éditer `AGENTS.md` à la main.
