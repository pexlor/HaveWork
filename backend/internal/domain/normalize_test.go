package domain

import (
	"testing"

	"recruitpulse/internal/model"
)

func TestNormalizeCategory(t *testing.T) {
	cases := map[string]string{
		"":                          "其他",
		"研发":                        "技术",
		"游戏程序":                      "技术",
		"产品经理":                      "产品",
		"产品运营":                      "运营",
		"商业运营":                      "运营",
		"数据分析":                      "数据",
		"商业分析类":                     "数据",
		"用户体验及设计":                   "设计",
		"游戏美术":                      "设计",
		"营销与公关":                     "市场与销售",
		"销售支持":                      "市场与销售",
		"政企":                        "市场与销售",
		"零售类":                       "运营",
		"物流&供应链":                    "运营",
		"客户体验":                      "运营",
		"金融类":                       "职能",
		"法律与公共策略":                   "职能",
		"职能 / 支持":                   "职能",
		"战略与投资":                     "职能",
		"游戏策划":                      "产品",
		"内容":                        "内容",
		"工程类":                       "技术",
		"算法类":                       "技术",
		"战略分析类":                     "职能",
		"客服类":                       "市场与销售",
		"引擎":                        "技术",
		"图形图像渲染":                    "技术",
		"经营策略":                      "运营",
		"审核策略":                      "运营",
		"数据仓库":                      "数据",
		"AIDPM":                     "产品",
		"组织文化":                      "职能",
		"视觉类":                       "设计",
		"采销类":                       "市场与销售",
		"仓储类":                       "运营",
		"区域业务":                      "运营",
		"平台管理":                      "运营",
		"消费者服务":                     "市场与销售",
		"语言":                        "内容",
		"电商":                        "运营",
		"高管":                        "职能",
		"企业服务":                      "市场与销售",
		"教育":                        "内容",
		"风控类":                       "职能",
		"管理类":                       "职能",
		"平台治理专家":                    "运营",
		"Business development":      "市场与销售",
		"Software development":      "技术",
		"Product management":        "产品",
		"AI & BI":                   "数据",
		"Customer support":          "市场与销售",
		"Service operations":        "运营",
		"Corporate affairs":         "职能",
		"HR":                        "职能",
		"Operational support":       "运营",
		"System security":           "技术",
		"Projects/processes/data":   "数据",
		"Operations & maintenance":  "技术",
		"Finance":                   "职能",
		"Project management (tech)": "技术",
		"Legal":                     "职能",
		"Admin":                     "职能",
		"Test Engineer":             "技术",
		"Information Technology":    "技术",
		"Global Operations":         "运营",
		"Commodity Platform":        "运营",
		"Apparel Supply Chain":      "运营",
		"Functional Management":     "职能",
		"International Logistics and Warehousing": "运营",
		"Digital Marketing":                       "市场与销售",
		"IT":                                      "技术",
		"IT运维":                                    "技术",
		"Quality":                                 "技术",
		"制造类":                                     "技术",
		"品质类":                                     "技术",
		"云服务":                                     "技术",
		"服务族":                                     "市场与销售",
		"财经":                                      "职能",
		"音频":                                      "内容",
		"Human Resources":                         "职能",
		"Procurement":                             "职能",
		"Merchandising":                           "运营",
		"Customer Service":                        "市场与销售",
		"Content management":                      "内容",
		"服务类":                                     "市场与销售",
		"公共类":                                     "职能",
		"国际化类":                                    "运营",
		"未知分类":                                    "其他",
	}
	for raw, want := range cases {
		if got := NormalizeCategory(raw); got != want {
			t.Errorf("NormalizeCategory(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestNormalizeCategoriesFillsRemainder(t *testing.T) {
	raw := []model.CategoryCount{
		{Name: "研发", Count: 30},
		{Name: "产品", Count: 10},
	}
	got := NormalizeCategories(raw, 50)
	byName := map[string]int{}
	for _, item := range got {
		byName[item.Name] = item.Count
	}
	if byName["技术"] != 30 || byName["产品"] != 10 || byName["其他"] != 10 {
		t.Fatalf("unexpected normalized categories: %#v", got)
	}
	if got[len(got)-1].Name != "其他" {
		t.Fatalf("expected 其他 last, got %#v", got)
	}
}
