package adapter

import (
	"context"
	"time"

	"recruitpulse/internal/model"
)

// Adapter fetches the current openings from one official company website.
type Adapter interface {
	Definition() model.CompanyDefinition
	Fetch(ctx context.Context, now time.Time) (model.AdapterResult, error)
}

// DefaultAdapters returns the configured public official recruitment sources.
func DefaultAdapters() []Adapter {
	return []Adapter{
		NewTencentAdapter(),
		NewAlibabaAdapter(),
		NewByteDanceAdapter(),
		NewBaiduAdapter(),
		NewMeituanAdapter(),
		NewKuaishouAdapter(),
		NewNetEaseAdapter(),
		NewXiaohongshuAdapter(),
		NewJDAdapter(),
		NewPDDAdapter(),
		NewXiaomiAdapter(),
		NewDewuAdapter(),
	}
}

// Definitions extracts company metadata from adapters in stable order.
func Definitions(adapters []Adapter) []model.CompanyDefinition {
	out := make([]model.CompanyDefinition, 0, len(adapters))
	for _, item := range adapters {
		out = append(out, item.Definition())
	}
	return out
}
