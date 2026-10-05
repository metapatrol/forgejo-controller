# forge-operator

Kubernetes operator for managing Forgejo forge resources.

## Chart Info

| Field | Value |
|---|---|
| Version | `0.11.2` |
| App Version | `0.11.2` |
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
| serviceMonitor.additionalLabels | object | `{}` |  |
| serviceMonitor.enabled | bool | `false` |  |
| serviceMonitor.honorLabels | bool | `false` |  |
| serviceMonitor.interval | string | `"30s"` |  |
| serviceMonitor.metricRelabelings | list | `[]` |  |
| serviceMonitor.namespace | string | `""` |  |
| serviceMonitor.relabelings | list | `[]` |  |
| serviceMonitor.scrapeTimeout | string | `""` |  |
| tolerations | list | `[]` |  |
| webhook.caBundle | string | `""` |  |
| webhook.certManager.enabled | bool | `false` |  |
| webhook.certManager.issuerRef | object | `{}` |  |
| webhook.enabled | bool | `false` |  |
| webhook.failurePolicy | string | `"Fail"` |  |
| webhook.secretName | string | `""` |  |
