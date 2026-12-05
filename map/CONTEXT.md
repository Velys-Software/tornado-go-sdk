# Lire la carte

[CLAUDE.md](CLAUDE.md) donne une ligne par concept. Ce fichier dit quels chemins
sont actifs et quels noms prêtent à confusion. La carte ne décrit ni la production
ni un déploiement.

## Univers

Tout le code de la bibliothèque est actif. Les tests et exemples ne sont pas listés.

## Noms en double

| Nom | Sens 1 | Sens 2 |
|---|---|---|
| Authentification d'un webhook | Clé partagée `X-Tornado-Webhook-Key` comparée : `webhook.go:39` | Signature `X-Tornado-Signature` (`t=…,v1=…`) sur le corps brut : `webhook.go:70`, `:122` |
| Événement | Événement de job (`completed`, `failed`, `progress`…) : `webhook.go:201` | Événement d'organisation : `webhook.go:270` |

## Frontières

Le SDK suit le contrat public de TornadoAPI (`TornadoAPI/docs/api-reference/`). Un champ ou une route ajoutés au serveur n'existent dans le SDK qu'une fois ajoutés ici et publiés ; comparer avec les huit autres SDK (`tornado-*-sdk`) pour garder la même surface.
