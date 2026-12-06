package proxy

import "context"

// NetworkService IDs are stable SystemConfiguration service UUIDs, not display names.
type NetworkService struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

// SystemConfiguration keeps the native proxy dictionary opaque. Its property-list
// representation preserves values that a JSON map would otherwise coerce or lose.
type SystemConfiguration interface {
	Services(context.Context) ([]NetworkService, error)
	Read(context.Context, string) (Value, error)
	Prepare(Value, bool, Settings) (Value, error)
	Status(Value) (bool, string, error)
	Equal(Value, Value) bool
	Write(context.Context, string, Value, Value) error
}

type networkServiceKey struct{}

func withNetworkService(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, networkServiceKey{}, id)
}

func selectedNetworkService(ctx context.Context) string {
	id, _ := ctx.Value(networkServiceKey{}).(string)
	return id
}
