# forgejo-controller-grafana-dashboard

Grafana dashboard for the forgejo-controller (deployed as a ConfigMap for the Grafana sidecar)

## Chart Info

| Field | Value |
|---|---|
| Version | `0.17.3` |
| App Version | `0.17.3` |
| Type | `application` |

## Usage

This chart deploys the Grafana dashboard for the forgejo-controller as a ConfigMap.
It is designed to work with the [Grafana sidecar](https://github.com/grafana/helm-charts/tree/main/charts/grafana#sidecar-for-dashboards)
which auto-discovers dashboards via a configurable label.

### Example

```yaml
grafana:
  dashboard:
    enabled: true
    label: grafana_dashboard
    labelValue: "1"
    folderAnnotation: grafana_folder
    folder: "Forgejo"
```

## Values

## Values

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| grafana.dashboard.enabled | bool | `true` | Enable the Grafana dashboard ConfigMap |
| grafana.dashboard.folder | string | `"Forgejo"` | Grafana folder name. Leave empty to use the default folder (no annotation set) |
| grafana.dashboard.folderAnnotation | string | `"grafana_folder"` | Annotation key used to specify the Grafana folder |
| grafana.dashboard.label | string | `"grafana_dashboard"` | Label key used by the Grafana sidecar to discover dashboards |
| grafana.dashboard.labelValue | string | `"1"` | Label value used by the Grafana sidecar |
