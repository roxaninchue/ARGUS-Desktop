package main

import (
	"context"

	"github.com/lacksonkapapahue/argus-desktop/internal/cloudai"
)

// StoreReply is one Add-ons Store call's answer: the gateway's status and JSON body, or an error.
type StoreReply struct {
	Status int    `json:"status"`
	Body   string `json:"body"`
	Error  string `json:"error,omitempty"`
}

// StoreAPI is the Add-ons Store's only way to the gateway (store.js gatewayBackend). The paths it may use are
// fixed in cloudai.StoreAllowed; the account token never reaches the page.
func (a *App) StoreAPI(method, path, body string) StoreReply {
	if cloudGateway == nil {
		return StoreReply{Error: "Argus Cloud is off"}
	}
	st, b, err := cloudGateway.Store(context.Background(), method, path, []byte(body))
	r := StoreReply{Status: st, Body: string(b)}
	if err != nil {
		r.Error = err.Error()
	}
	return r
}

var _ = cloudai.StoreAllowed
