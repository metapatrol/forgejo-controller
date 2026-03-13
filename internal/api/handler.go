// Package api implements the HTTP API handlers for the platform-operator REST API.
package api

import (
	"encoding/json"
	"net/http"

	"sigs.k8s.io/controller-runtime/pkg/client"

	openapi "forgejo.metapatrol.local/platform/platform-operator/api"
)

// Handler implements openapi.ServerInterface, serving platform resources from Kubernetes.
type Handler struct {
	client client.Client
}

// NewHandler creates a new Handler backed by the given Kubernetes client.
func NewHandler(c client.Client) *Handler {
	return &Handler{client: c}
}

// writeJSON writes v as a JSON response with the given status code.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeNotFound writes a 404 JSON response.
func writeNotFound(w http.ResponseWriter, name string) {
	writeJSON(w, http.StatusNotFound, openapi.ErrorResponse{
		Message: "not found: " + name,
	})
}

// --- Health / Meta ----------------------------------------------------------------

func (h *Handler) Healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, openapi.HealthResponse{Status: "ok"})
}

func (h *Handler) Version(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, openapi.VersionInfo{})
}

// --- Platform ---------------------------------------------------------------------

func (h *Handler) ListPlatforms(w http.ResponseWriter, r *http.Request, params openapi.ListPlatformsParams) {
	// TODO: implement — read from Kubernetes (#18)
	writeJSON(w, http.StatusOK, openapi.PlatformList{
		Items: []openapi.Platform{},
		Meta:  openapi.ListMeta{},
	})
}

func (h *Handler) GetPlatform(w http.ResponseWriter, r *http.Request, name openapi.Name) {
	// TODO: implement — read from Kubernetes (#18)
	writeNotFound(w, string(name))
}

// --- ForgeOrganization -----------------------------------------------------------

func (h *Handler) ListForgeOrganizations(w http.ResponseWriter, r *http.Request, params openapi.ListForgeOrganizationsParams) {
	writeJSON(w, http.StatusOK, openapi.ForgeOrganizationList{
		Items: []openapi.ForgeOrganization{},
		Meta:  openapi.ListMeta{},
	})
}

func (h *Handler) GetForgeOrganization(w http.ResponseWriter, r *http.Request, name openapi.Name) {
	writeNotFound(w, string(name))
}

// --- ForgeRepository -------------------------------------------------------------

func (h *Handler) ListForgeRepositories(w http.ResponseWriter, r *http.Request, params openapi.ListForgeRepositoriesParams) {
	writeJSON(w, http.StatusOK, openapi.ForgeRepositoryList{
		Items: []openapi.ForgeRepository{},
		Meta:  openapi.ListMeta{},
	})
}

func (h *Handler) GetForgeRepository(w http.ResponseWriter, r *http.Request, name openapi.Name) {
	writeNotFound(w, string(name))
}

// --- ForgeTeam -------------------------------------------------------------------

func (h *Handler) ListForgeTeams(w http.ResponseWriter, r *http.Request, params openapi.ListForgeTeamsParams) {
	writeJSON(w, http.StatusOK, openapi.ForgeTeamList{
		Items: []openapi.ForgeTeam{},
		Meta:  openapi.ListMeta{},
	})
}

func (h *Handler) GetForgeTeam(w http.ResponseWriter, r *http.Request, name openapi.Name) {
	writeNotFound(w, string(name))
}

// --- TeamMember ------------------------------------------------------------------

func (h *Handler) ListTeamMembers(w http.ResponseWriter, r *http.Request, params openapi.ListTeamMembersParams) {
	writeJSON(w, http.StatusOK, openapi.TeamMemberList{
		Items: []openapi.TeamMember{},
		Meta:  openapi.ListMeta{},
	})
}

func (h *Handler) GetTeamMember(w http.ResponseWriter, r *http.Request, name openapi.Name) {
	writeNotFound(w, string(name))
}

// --- CIOrganizationSecret --------------------------------------------------------

func (h *Handler) ListCIOrganizationSecrets(w http.ResponseWriter, r *http.Request, params openapi.ListCIOrganizationSecretsParams) {
	writeJSON(w, http.StatusOK, openapi.CIOrganizationSecretList{
		Items: []openapi.CIOrganizationSecret{},
		Meta:  openapi.ListMeta{},
	})
}

func (h *Handler) GetCIOrganizationSecret(w http.ResponseWriter, r *http.Request, name openapi.Name) {
	writeNotFound(w, string(name))
}

// --- CIRepositorySecret ----------------------------------------------------------

func (h *Handler) ListCIRepositorySecrets(w http.ResponseWriter, r *http.Request, params openapi.ListCIRepositorySecretsParams) {
	writeJSON(w, http.StatusOK, openapi.CIRepositorySecretList{
		Items: []openapi.CIRepositorySecret{},
		Meta:  openapi.ListMeta{},
	})
}

func (h *Handler) GetCIRepositorySecret(w http.ResponseWriter, r *http.Request, name openapi.Name) {
	writeNotFound(w, string(name))
}
