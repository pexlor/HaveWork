package domain

import (
	"sort"
	"strings"

	"recruitpulse/internal/model"
)

// JobFamilies is the stable display order of normalized job families.
var JobFamilies = []string{
	"技术",
	"产品",
	"运营",
	"设计",
	"数据",
	"市场与销售",
	"职能",
	"内容",
	"其他",
}

var familyRules = []struct {
	family   string
	keywords []string
}{
	{"运营", []string{"运营", "零售", "物流", "供应链", "仓储", "电商", "区域业务", "客户体验", "经营策略", "审核策略", "审核", "平台管理", "平台治理", "国际化", "operation", "supply chain", "logistics", "warehousing", "commodity platform", "merchandising", "vacation"}},
	{"数据", []string{"数据", "商业分析", "数据分析", "data", "ai & bi", "business intelligence"}},
	{"产品", []string{"产品", "游戏策划", "aidpm", "product"}},
	{"设计", []string{"设计", "用户体验", "美术", "艺术", "视觉", "design"}},
	{"技术", []string{"技术", "研发", "开发", "算法", "软件", "工程", "架构", "基础架构", "运维", "测试", "安全", "硬件", "客户端", "后端", "服务端", "前端", "程序", "人工智能", "引擎", "渲染", "图形图像", "机器学习", "深度学习", "大模型", "云计算", "搜索", "推荐", "质量", "存储", "编译器", "it", "tech", "software", "engineering", "engineer", "developer", "security", "information technology", "quality", "制造", "品质", "云服务", "operations & maintenance", "operations and maintenance", "maintenance"}},
	{"市场与销售", []string{"市场", "销售", "商务", "采销", "bd", "营销", "公关", "商业化", "客服", "消费者服务", "企业服务", "政企", "服务类", "服务族", "marketing", "sales", "business development", "customer support", "customer service"}},
	{"职能", []string{"职能", "人力", "hr", "财务", "金融", "法务", "法律", "行政", "战略", "投资", "管理", "政府关系", "采购", "内审", "综合", "公共类", "公共事务", "高管", "组织文化", "风控", "财经", "functional management", "corporate affairs", "finance", "legal", "admin", "human resources", "procurement"}},
	{"内容", []string{"内容", "编辑", "策划", "语言", "教育", "content", "音频", "文案"}},
}

// NormalizeCategory maps a company-specific category name to a unified family.
func NormalizeCategory(raw string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	if value == "" {
		return "其他"
	}
	if strings.Contains(value, "operations & maintenance") || strings.Contains(value, "operations and maintenance") {
		return "技术"
	}
	for _, rule := range familyRules {
		for _, keyword := range rule.keywords {
			if keyword == "it" {
				if !containsASCIIWord(value, keyword) {
					continue
				}
			} else if !strings.Contains(value, keyword) {
				continue
			}
			return rule.family
		}
	}
	return "其他"
}

func containsASCIIWord(value, word string) bool {
	for start := 0; start <= len(value)-len(word); {
		index := strings.Index(value[start:], word)
		if index < 0 {
			return false
		}
		index += start
		beforeOK := index == 0 || !isASCIIAlphaNumeric(value[index-1])
		after := index + len(word)
		afterOK := after >= len(value) || !isASCIIAlphaNumeric(value[after])
		if beforeOK && afterOK {
			return true
		}
		start = index + len(word)
	}
	return false
}

func isASCIIAlphaNumeric(value byte) bool {
	return (value >= 'a' && value <= 'z') || (value >= 'A' && value <= 'Z') || (value >= '0' && value <= '9')
}

// NormalizeCategories converts raw category counts into unified families.
// The totalJobs argument is used only to keep the sum aligned when a source
// does not expose every category bucket.
func NormalizeCategories(raw []model.CategoryCount, totalJobs int) []model.CategoryCount {
	sums := make(map[string]int)
	for _, item := range raw {
		family := NormalizeCategory(item.Name)
		sums[family] += item.Count
	}

	classified := 0
	for _, family := range JobFamilies {
		classified += sums[family]
	}
	if totalJobs > classified {
		sums["其他"] += totalJobs - classified
	}

	out := make([]model.CategoryCount, 0, len(JobFamilies))
	for _, family := range JobFamilies {
		if count := sums[family]; count > 0 {
			out = append(out, model.CategoryCount{Name: family, Count: count})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return familyRank(out[i].Name) < familyRank(out[j].Name)
	})
	return out
}

// SortCategoryCounts sorts counts descending, then by family order.
func SortCategoryCounts(items []model.CategoryCount) []model.CategoryCount {
	out := append([]model.CategoryCount(nil), items...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return familyRank(out[i].Name) < familyRank(out[j].Name)
	})
	return out
}

// SortedTopLocations returns location counts sorted descending and truncated.
func SortedTopLocations(items []model.CategoryCount, limit int) []model.CategoryCount {
	out := append([]model.CategoryCount(nil), items...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func familyRank(name string) int {
	for i, family := range JobFamilies {
		if family == name {
			return i
		}
	}
	return len(JobFamilies)
}
