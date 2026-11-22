package response

import "multi-tenant-hybrid-search/domain"

type TenantDTO struct {
	ID   string `json:"id" example:"3f8a1c52-7d0e-4b8e-9a53-2c1d5e6f7a80"`
	Name string `json:"name" example:"Acme"`
}

// UserDTO keeps email before id: the JSON key order is part of the byte-for-byte API contract.
type UserDTO struct {
	Email string `json:"email" example:"alice@acme.test"`
	ID    string `json:"id" example:"3f8a1c52-7d0e-4b8e-9a53-2c1d5e6f7a80"`
}

// MeResponse is the body of GET /api/v1/me.
type MeResponse struct {
	Tenant TenantDTO `json:"tenant"`
	User   UserDTO   `json:"user"`
}

func ToMeResponse(t domain.Tenant, u domain.User) MeResponse {
	return MeResponse{Tenant: TenantDTO{ID: t.ID, Name: t.Name}, User: UserDTO{Email: u.Email, ID: u.ID}}
}
