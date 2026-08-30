# forge-operator

Kubernetes operator for managing Forgejo forge resources.

## Chart Info

| Field | Value |
|---|---|
| Version | `0.3.0` |
| App Version | `0.3.0` |
| Type | `application` |

## Values

## Values

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| affinity | object | `{}` |  |
| env | list | `[]` |  |
| envFrom | list | `[]` |  |
| fullnameOverride | string | `""` |  |
| image.pullPolicy | string | `"IfNotPresent"` |  |
| image.repository | string | `"zot.metapatrol.local/images/platform/forge-operator"` |  |
| image.tag | string | `""` |  |
| imagePullSecrets | list | `[]` |  |
| logging.format | string | `"json"` |  |
| manager.healthProbeBindAddress | string | `":8081"` |  |
| manager.leaderElect | bool | `false` |  |
| manager.metricsBindAddress | string | `":8080"` |  |
| nameOverride | string | `""` |  |
| nodeSelector | object | `{}` |  |
| podAnnotations | object | `{}` |  |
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
