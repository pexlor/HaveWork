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
		NewXiaomiAdapter(),
		NewDewuAdapter(),
		NewTencentIEGAdapter(),
		NewCtripAdapter(),
		NewOPPOAdapter(),
		NewHonorAdapter(),
		NewVivoAdapter(),
		NewSHEINAdapter(),
		NewHuaweiAdapter(),
		NewMihoyoAdapter(),
		NewZTEAdapter(),
	}
}

func socialRecruitmentTypes(total int) map[string]int {
	return recruitmentTypesOrNil(map[string]int{"社招": total})
}

func recruitmentTypesOrNil(types map[string]int) map[string]int {
	out := make(map[string]int, len(types))
	for name, count := range types {
		if count > 0 {
			out[name] += count
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// Definitions extracts company metadata from adapters in stable order.
func Definitions(adapters []Adapter) []model.CompanyDefinition {
	out := make([]model.CompanyDefinition, 0, len(adapters))
	for _, item := range adapters {
		out = append(out, item.Definition())
	}
	return out
}
