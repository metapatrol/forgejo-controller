{{/*
Expand the name of the chart.
*/}}
{{- define "forge-operator.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
*/}}
{{- define "forge-operator.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{/*
Create chart label.
*/}}
{{- define "forge-operator.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels.
*/}}
{{- define "forge-operator.labels" -}}
helm.sh/chart: {{ include "forge-operator.chart" . }}
{{ include "forge-operator.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/*
Selector labels.
*/}}
{{- define "forge-operator.selectorLabels" -}}
app.kubernetes.io/name: {{ include "forge-operator.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
ServiceAccount name.
*/}}
{{- define "forge-operator.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "forge-operator.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{/*
Image reference.
*/}}
{{- /*
  The image tag. An explicit .Values.image.tag always wins; otherwise it is
  appVersion, the image released together with this chart.

  The build metadata of the chart version is not a reliable source for it.
  Flux appends a twelve-character suffix in two cases that look alike:

    GitRepository, reconcileStrategy: Revision   0.3.0+<commit>      an image exists
    OCIRepository (chartRef)                     0.3.0+<oci digest>  no such image

  Reading the suffix by default broke the second case, which is how the
  platform consumes released charts: the Pod asked for an image named after
  the chart's digest. A cluster that tracks a branch from Git opts in with
  image.tagFromChartVersion, and CI pushes every commit on main under that
  twelve-character tag so the reference resolves.
*/ -}}
{{- define "forge-operator.image" -}}
{{- $tag := .Values.image.tag -}}
{{- if not $tag -}}
  {{- $parts := splitList "+" .Chart.Version -}}
  {{- if and .Values.image.tagFromChartVersion (gt (len $parts) 1) -}}
    {{- $tag = last $parts -}}
  {{- else -}}
    {{- $tag = .Chart.AppVersion -}}
  {{- end -}}
{{- end -}}
{{- printf "%s:%s" .Values.image.repository $tag }}
{{- end }}

{{/*
The metrics port, taken from manager.metricsBindAddress so the Service, the
container port and the flag cannot drift apart. ":8080" and "0.0.0.0:8080" both
yield 8080.
*/}}
{{- define "forge-operator.metricsPort" -}}
{{- $addr := .Values.manager.metricsBindAddress | toString -}}
{{- last (splitList ":" $addr) -}}
{{- end }}

{{/*
The webhook Service's name. The API server reaches the webhook through it, and
the serving certificate has to be valid for it.
*/}}
{{- define "forge-operator.webhookServiceName" -}}
{{- printf "%s-webhook-service" (include "forge-operator.fullname" .) -}}
{{- end }}

{{/*
The Secret holding the webhook's serving certificate: the one cert-manager
writes, or the one the values name.
*/}}
{{- define "forge-operator.webhookSecretName" -}}
{{- if .Values.webhook.certManager.enabled -}}
{{- printf "%s-webhook-tls" (include "forge-operator.fullname" .) -}}
{{- else -}}
{{- required "webhook.enabled needs a serving certificate: set webhook.certManager.enabled, or webhook.secretName and webhook.caBundle" .Values.webhook.secretName -}}
{{- end -}}
{{- end }}
