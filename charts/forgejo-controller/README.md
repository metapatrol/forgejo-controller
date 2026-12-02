# forgejo-controller

Kubernetes operator for managing Forgejo forge resources.

## Chart Info

| Field | Value |
|---|---|
| Version | `0.17.0` |
| App Version | `0.17.0` |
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
| image.repository | string | `"ghcr.io/metapatrol/forgejo-controller"` |  |
| image.tag | string | `""` |  |
| image.tagFromChartVersion | bool | `false` | Take the image tag from the chart version's build metadata (`0.3.0+ab12cd34ef56` -> `ab12cd34ef56`) instead of appVersion. Only for a chart read from a GitRepository with `reconcileStrategy: Revision`, where that suffix is a commit CI has built. Leave it off for a released chart: Flux appends the OCI digest there, and no image carries that tag. |
| imagePullSecrets | list | `[]` |  |
| logging.format | string | `"json"` |  |
| manager.healthProbeBindAddress | string | `":8081"` |  |
| manager.leaderElect | bool | `false` |  |
| manager.metricsBindAddress | string | `":8080"` |  |
| nameOverride | string | `""` |  |
| networkPolicy.egress.apiServer.cidrs | list | `[]` |  |
| networkPolicy.egress.apiServer.ports[0] | int | `6443` |  |
| networkPolicy.egress.apiServer.ports[1] | int | `443` |  |
| networkPolicy.egress.dns.namespaceSelector.matchLabels."kubernetes.io/metadata.name" | string | `"kube-system"` |  |
| networkPolicy.egress.dns.podSelector.matchLabels.k8s-app | string | `"kube-dns"` |  |
| networkPolicy.egress.enabled | bool | `false` |  |
| networkPolicy.egress.to | list | `[]` |  |
| networkPolicy.enabled | bool | `false` |  |
| networkPolicy.metrics.from | list | `[]` |  |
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
