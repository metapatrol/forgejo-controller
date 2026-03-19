# platform-operator

Kubernetes operator for managing Forgejo, Woodpecker CI, and Mattermost platform resources.

## Chart Info

| Field | Value |
|---|---|
| Version | `1.1.0` |
| App Version | `1.1.0` |
| Type | `application` |

## Values

## Values

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| affinity | object | `{}` |  |
| auth.configSecretRef.key | string | `"auth.yaml"` |  |
| auth.configSecretRef.name | string | `""` |  |
| auth.enabled | bool | `false` |  |
| env | list | `[]` |  |
| envFrom | list | `[]` |  |
| fullnameOverride | string | `""` |  |
| image.pullPolicy | string | `"IfNotPresent"` |  |
| image.repository | string | `"zot.metapatrol.local/platform/platform-operator"` |  |
| image.tag | string | `""` |  |
| imagePullSecrets | list | `[]` |  |
| logging.format | string | `"json"` |  |
| manager.apiBindAddress | string | `":8090"` |  |
| manager.healthProbeBindAddress | string | `":8081"` |  |
| manager.leaderElect | bool | `false` |  |
| manager.metricsBindAddress | string | `":8080"` |  |
| nameOverride | string | `""` |  |
| nodeSelector | object | `{}` |  |
| rbac.create | bool | `true` |  |
| replicaCount | int | `1` |  |
| resources.limits.cpu | string | `"500m"` |  |
| resources.limits.memory | string | `"256Mi"` |  |
| resources.requests.cpu | string | `"50m"` |  |
| resources.requests.memory | string | `"64Mi"` |  |
| serviceAccount.annotations | object | `{}` |  |
| serviceAccount.create | bool | `true` |  |
| serviceAccount.name | string | `""` |  |
| tolerations | list | `[]` |  |
| webhook.certManager.enabled | bool | `false` |  |
| webhook.enabled | bool | `false` |  |
