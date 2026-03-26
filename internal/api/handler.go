// Package api implements the HTTP API handlers for the platform-operator REST API.
package api

import (
	"context"
	"encoding/json"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	openapi "forgejo.metapatrol.local/platform/platform-operator/api"
	platformv1alpha1 "forgejo.metapatrol.local/platform/platform-operator/api/v1alpha1"
)

const defaultLimit = 50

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

// writeInternalError writes a 500 JSON response.
func writeInternalError(w http.ResponseWriter, err error) {
	writeJSON(w, http.StatusInternalServerError, openapi.ErrorResponse{
		Message: err.Error(),
	})
}

// listOptions builds controller-runtime ListOptions from cursor and limit params.
func listOptions(cursor *string, limit *int) []client.ListOption {
	opts := []client.ListOption{}
	if cursor != nil && *cursor != "" {
		opts = append(opts, client.Continue(*cursor))
	}
	lim := defaultLimit
	if limit != nil && *limit > 0 {
		lim = *limit
	}
	opts = append(opts, client.Limit(int64(lim)))
	return opts
}

// nextCursor extracts the continue token from a K8s list (nil if last page).
func nextCursor(continueToken string) *string {
	if continueToken == "" {
		return nil
	}
	return &continueToken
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
	var list platformv1alpha1.PlatformList
	if err := h.client.List(context.Background(), &list, listOptions(params.Cursor, params.Limit)...); err != nil {
		writeInternalError(w, err)
		return
	}
	items := make([]openapi.Platform, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, mapPlatform(&list.Items[i]))
	}
	writeJSON(w, http.StatusOK, openapi.PlatformList{
		Items: items,
		Meta:  openapi.ListMeta{NextCursor: nextCursor(list.Continue)},
	})
}

func (h *Handler) GetPlatform(w http.ResponseWriter, r *http.Request, name openapi.Name) {
	var obj platformv1alpha1.Platform
	if err := h.client.Get(context.Background(), client.ObjectKey{Name: name}, &obj); err != nil {
		writeNotFound(w, name)
		return
	}
	writeJSON(w, http.StatusOK, mapPlatform(&obj))
}

func mapPlatform(o *platformv1alpha1.Platform) openapi.Platform {
	return openapi.Platform{
		Name: o.Name,
		Spec: openapi.PlatformSpec{
			Forgejo:    openapi.ServiceConfig{Url: o.Spec.Forgejo.URL, Insecure: &o.Spec.Forgejo.Insecure},
			Woodpecker: openapi.ServiceConfig{Url: o.Spec.Woodpecker.URL, Insecure: &o.Spec.Woodpecker.Insecure},
		},
		Status: mapResourceStatus(o.Status.Phase, o.Status.LastSyncedAt),
	}
}

// --- ForgeOrganization -----------------------------------------------------------

func (h *Handler) ListForgeOrganizations(w http.ResponseWriter, r *http.Request, params openapi.ListForgeOrganizationsParams) {
	var list platformv1alpha1.ForgeOrganizationList
	if err := h.client.List(context.Background(), &list, listOptions(params.Cursor, params.Limit)...); err != nil {
		writeInternalError(w, err)
		return
	}
	items := make([]openapi.ForgeOrganization, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, mapForgeOrganization(&list.Items[i]))
	}
	writeJSON(w, http.StatusOK, openapi.ForgeOrganizationList{
		Items: items,
		Meta:  openapi.ListMeta{NextCursor: nextCursor(list.Continue)},
	})
}

func (h *Handler) GetForgeOrganization(w http.ResponseWriter, r *http.Request, name openapi.Name) {
	var obj platformv1alpha1.ForgeOrganization
	if err := h.client.Get(context.Background(), client.ObjectKey{Name: name}, &obj); err != nil {
		writeNotFound(w, name)
		return
	}
	writeJSON(w, http.StatusOK, mapForgeOrganization(&obj))
}

func mapForgeOrganization(o *platformv1alpha1.ForgeOrganization) openapi.ForgeOrganization {
	vis := openapi.ForgeOrganizationSpecVisibility(o.Spec.Visibility)
	return openapi.ForgeOrganization{
		Name:   o.Name,
		Spec:   openapi.ForgeOrganizationSpec{DisplayName: &o.Spec.DisplayName, Visibility: &vis},
		Status: mapResourceStatus(o.Status.Phase, o.Status.LastSyncedAt),
	}
}

// --- ForgeRepository -------------------------------------------------------------

func (h *Handler) ListForgeRepositories(w http.ResponseWriter, r *http.Request, params openapi.ListForgeRepositoriesParams) {
	var list platformv1alpha1.ForgeRepositoryList
	if err := h.client.List(context.Background(), &list, listOptions(params.Cursor, params.Limit)...); err != nil {
		writeInternalError(w, err)
		return
	}
	items := make([]openapi.ForgeRepository, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, mapForgeRepository(&list.Items[i]))
	}
	writeJSON(w, http.StatusOK, openapi.ForgeRepositoryList{
		Items: items,
		Meta:  openapi.ListMeta{NextCursor: nextCursor(list.Continue)},
	})
}

func (h *Handler) GetForgeRepository(w http.ResponseWriter, r *http.Request, name openapi.Name) {
	var obj platformv1alpha1.ForgeRepository
	if err := h.client.Get(context.Background(), client.ObjectKey{Name: name}, &obj); err != nil {
		writeNotFound(w, name)
		return
	}
	writeJSON(w, http.StatusOK, mapForgeRepository(&obj))
}

func mapForgeRepository(o *platformv1alpha1.ForgeRepository) openapi.ForgeRepository {
	ciEnabled := o.Spec.CI != nil && o.Spec.CI.Enabled
	htmlURL := o.Status.HTMLURL
	phase := openapi.ForgeRepositoryStatusPhase(o.Status.Phase)
	return openapi.ForgeRepository{
		Name: o.Name,
		Spec: openapi.ForgeRepositorySpec{
			Organization: o.Spec.OrganizationRef,
			Description:  &o.Spec.Description,
			Private:      &o.Spec.Private,
			CiEnabled:    &ciEnabled,
		},
		Status: &openapi.ForgeRepositoryStatus{
			Phase:   &phase,
			HtmlURL: &htmlURL,
		},
	}
}

// --- ForgeTeam -------------------------------------------------------------------

func (h *Handler) ListForgeTeams(w http.ResponseWriter, r *http.Request, params openapi.ListForgeTeamsParams) {
	var list platformv1alpha1.ForgeTeamList
	if err := h.client.List(context.Background(), &list, listOptions(params.Cursor, params.Limit)...); err != nil {
		writeInternalError(w, err)
		return
	}
	items := make([]openapi.ForgeTeam, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, mapForgeTeam(&list.Items[i]))
	}
	writeJSON(w, http.StatusOK, openapi.ForgeTeamList{
		Items: items,
		Meta:  openapi.ListMeta{NextCursor: nextCursor(list.Continue)},
	})
}

func (h *Handler) GetForgeTeam(w http.ResponseWriter, r *http.Request, name openapi.Name) {
	var obj platformv1alpha1.ForgeTeam
	if err := h.client.Get(context.Background(), client.ObjectKey{Name: name}, &obj); err != nil {
		writeNotFound(w, name)
		return
	}
	writeJSON(w, http.StatusOK, mapForgeTeam(&obj))
}

func mapForgeTeam(o *platformv1alpha1.ForgeTeam) openapi.ForgeTeam {
	perm := openapi.ForgeTeamSpecPermission(o.Spec.Permission)
	return openapi.ForgeTeam{
		Name: o.Name,
		Spec: openapi.ForgeTeamSpec{
			Organization: o.Spec.OrganizationRef,
			Permission:   perm,
			Members:      &o.Spec.Members,
		},
		Status: mapResourceStatus(o.Status.Phase, o.Status.LastSyncedAt),
	}
}

// --- PlatformUser ----------------------------------------------------------------

func (h *Handler) ListPlatformUsers(w http.ResponseWriter, r *http.Request, params openapi.ListPlatformUsersParams) {
	var list platformv1alpha1.PlatformUserList
	if err := h.client.List(context.Background(), &list, listOptions(params.Cursor, params.Limit)...); err != nil {
		writeInternalError(w, err)
		return
	}
	items := make([]openapi.PlatformUser, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, mapPlatformUser(&list.Items[i]))
	}
	writeJSON(w, http.StatusOK, openapi.PlatformUserList{
		Items: items,
		Meta:  openapi.ListMeta{NextCursor: nextCursor(list.Continue)},
	})
}

func (h *Handler) GetPlatformUser(w http.ResponseWriter, r *http.Request, name openapi.Name) {
	var obj platformv1alpha1.PlatformUser
	if err := h.client.Get(context.Background(), client.ObjectKey{Name: name}, &obj); err != nil {
		writeNotFound(w, name)
		return
	}
	writeJSON(w, http.StatusOK, mapPlatformUser(&obj))
}

func mapPlatformUser(o *platformv1alpha1.PlatformUser) openapi.PlatformUser {
	phase := openapi.PlatformUserStatusPhase(o.Status.Phase)
	return openapi.PlatformUser{
		Name: o.Name,
		Spec: openapi.PlatformUserSpec{
			Username:       o.Spec.Username,
			Email:          openapi_types.Email(o.Spec.Email),
			FullName:       &o.Spec.FullName,
			SshPublicKey:   &o.Spec.SSHPublicKey,
			ServiceAccount: &o.Spec.ServiceAccount,
		},
		Status: &openapi.PlatformUserStatus{
			Phase:            &phase,
			ForgeUserCreated: &o.Status.ForgeUserCreated,
		},
	}
}

// --- TeamMember ------------------------------------------------------------------

func (h *Handler) ListTeamMembers(w http.ResponseWriter, r *http.Request, params openapi.ListTeamMembersParams) {
	var list platformv1alpha1.TeamMemberList
	if err := h.client.List(context.Background(), &list, listOptions(params.Cursor, params.Limit)...); err != nil {
		writeInternalError(w, err)
		return
	}
	items := make([]openapi.TeamMember, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, mapTeamMember(&list.Items[i]))
	}
	writeJSON(w, http.StatusOK, openapi.TeamMemberList{
		Items: items,
		Meta:  openapi.ListMeta{NextCursor: nextCursor(list.Continue)},
	})
}

func (h *Handler) GetTeamMember(w http.ResponseWriter, r *http.Request, name openapi.Name) {
	var obj platformv1alpha1.TeamMember
	if err := h.client.Get(context.Background(), client.ObjectKey{Name: name}, &obj); err != nil {
		writeNotFound(w, name)
		return
	}
	writeJSON(w, http.StatusOK, mapTeamMember(&obj))
}

func mapTeamMember(o *platformv1alpha1.TeamMember) openapi.TeamMember {
	phase := openapi.TeamMemberStatusPhase(o.Status.Phase)
	role := openapi.TeamMemberSpecRole(o.Spec.Role)
	return openapi.TeamMember{
		Name: o.Name,
		Spec: openapi.TeamMemberSpec{
			UserRef:      o.Spec.UserRef,
			Organization: o.Spec.OrganizationRef,
			Team:         &o.Spec.Team,
			Role:         &role,
		},
		Status: &openapi.TeamMemberStatus{
			Phase: &phase,
		},
	}
}

// --- CIOrganizationSecret --------------------------------------------------------

func (h *Handler) ListCIOrganizationSecrets(w http.ResponseWriter, r *http.Request, params openapi.ListCIOrganizationSecretsParams) {
	var list platformv1alpha1.CIOrganizationSecretList
	if err := h.client.List(context.Background(), &list, listOptions(params.Cursor, params.Limit)...); err != nil {
		writeInternalError(w, err)
		return
	}
	items := make([]openapi.CIOrganizationSecret, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, mapCIOrganizationSecret(&list.Items[i]))
	}
	writeJSON(w, http.StatusOK, openapi.CIOrganizationSecretList{
		Items: items,
		Meta:  openapi.ListMeta{NextCursor: nextCursor(list.Continue)},
	})
}

func (h *Handler) GetCIOrganizationSecret(w http.ResponseWriter, r *http.Request, name openapi.Name) {
	var obj platformv1alpha1.CIOrganizationSecret
	if err := h.client.Get(context.Background(), client.ObjectKey{Name: name}, &obj); err != nil {
		writeNotFound(w, name)
		return
	}
	writeJSON(w, http.StatusOK, mapCIOrganizationSecret(&obj))
}

func mapCIOrganizationSecret(o *platformv1alpha1.CIOrganizationSecret) openapi.CIOrganizationSecret {
	events := make([]openapi.WoodpeckerSecretSpecEvents, 0, len(o.Spec.Woodpecker.Events))
	for _, e := range o.Spec.Woodpecker.Events {
		events = append(events, openapi.WoodpeckerSecretSpecEvents(e))
	}
	syncedTo := o.Status.SyncedTo
	phase := openapi.CISecretStatusPhase(o.Status.Phase)
	return openapi.CIOrganizationSecret{
		Name: o.Name,
		Spec: openapi.CIOrganizationSecretSpec{
			Organization: o.Spec.OrganizationRef,
			Woodpecker:   openapi.WoodpeckerSecretSpec{Name: o.Spec.Woodpecker.Name, Events: &events},
		},
		Status: &openapi.CISecretStatus{
			Phase:    &phase,
			SyncedTo: &syncedTo,
		},
	}
}

// --- CIRepositorySecret ----------------------------------------------------------

func (h *Handler) ListCIRepositorySecrets(w http.ResponseWriter, r *http.Request, params openapi.ListCIRepositorySecretsParams) {
	var list platformv1alpha1.CIRepositorySecretList
	if err := h.client.List(context.Background(), &list, listOptions(params.Cursor, params.Limit)...); err != nil {
		writeInternalError(w, err)
		return
	}
	items := make([]openapi.CIRepositorySecret, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, mapCIRepositorySecret(&list.Items[i]))
	}
	writeJSON(w, http.StatusOK, openapi.CIRepositorySecretList{
		Items: items,
		Meta:  openapi.ListMeta{NextCursor: nextCursor(list.Continue)},
	})
}

func (h *Handler) GetCIRepositorySecret(w http.ResponseWriter, r *http.Request, name openapi.Name) {
	var obj platformv1alpha1.CIRepositorySecret
	if err := h.client.Get(context.Background(), client.ObjectKey{Name: name}, &obj); err != nil {
		writeNotFound(w, name)
		return
	}
	writeJSON(w, http.StatusOK, mapCIRepositorySecret(&obj))
}

func mapCIRepositorySecret(o *platformv1alpha1.CIRepositorySecret) openapi.CIRepositorySecret {
	events := make([]openapi.WoodpeckerSecretSpecEvents, 0, len(o.Spec.Woodpecker.Events))
	for _, e := range o.Spec.Woodpecker.Events {
		events = append(events, openapi.WoodpeckerSecretSpecEvents(e))
	}
	syncedTo := o.Status.SyncedTo
	phase := openapi.CISecretStatusPhase(o.Status.Phase)
	return openapi.CIRepositorySecret{
		Name: o.Name,
		Spec: openapi.CIRepositorySecretSpec{
			Repository: o.Spec.RepositoryRef,
			Woodpecker: openapi.WoodpeckerSecretSpec{Name: o.Spec.Woodpecker.Name, Events: &events},
		},
		Status: &openapi.CISecretStatus{
			Phase:    &phase,
			SyncedTo: &syncedTo,
		},
	}
}

// --- helpers ---------------------------------------------------------------------

func mapResourceStatus(phase string, lastSyncedAt interface{ }) *openapi.ResourceStatus {
	p := openapi.ResourceStatusPhase(phase)
	return &openapi.ResourceStatus{Phase: &p}
}
