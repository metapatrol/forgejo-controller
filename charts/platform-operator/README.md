# platform-operator

Kubernetes operator for managing platform-level resources as CRDs

## Chart Info

| Field | Value |
|---|---|
| Version | `1.0.0` |
| App Version | `1.0.0` |
| Type | `application` |

## Values

## Values

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| affinity | object | `{}` | Affinity rules |
| containerSecurityContext | object | `{"allowPrivilegeEscalation":false,"capabilities":{"drop":["ALL"]},"readOnlyRootFilesystem":true}` | Security context for the container |
| fullnameOverride | string | `""` | Override the full resource name prefix |
| image.pullPolicy | string | `"IfNotPresent"` | Image pull policy |
| image.repository | string | `"zot.metapatrol.local/platform/platformd"` | Container image repository |
| image.tag | string | `""` | Overrides the image tag; defaults to Chart.appVersion |
| imagePullSecrets | list | `[]` | Image pull secrets (e.g. for private registries) |
| leaderElection | object | `{"enabled":true}` | Enable leader election (recommended for multi-replica deployments) |
| nameOverride | string | `""` | Override the chart name |
| nodeSelector | object | `{}` | Node selector |
| podAnnotations | object | `{"prometheus.io/path":"/metrics","prometheus.io/port":"8080","prometheus.io/scrape":"true"}` | Annotations for the Pod |
| podSecurityContext | object | `{"fsGroup":65532,"runAsNonRoot":true,"runAsUser":65532}` | Security context for the Pod |
| replicaCount | int | `1` | Number of replicas |
| resources | object | `{"limits":{"memory":"128Mi"},"requests":{"cpu":"10m","memory":"64Mi"}}` | Resource requests and limits |
| serviceAccount.annotations | object | `{}` | Annotations to add to the ServiceAccount |
| serviceAccount.create | bool | `true` | Create a dedicated ServiceAccount |
| serviceAccount.name | string | `""` | Name override; defaults to the full name |
| tolerations | list | `[]` | Tolerations |
