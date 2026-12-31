package adapter

import (
	"net/url"
	"testing"
)

func TestKuaishouCanonicalQuery(t *testing.T) {
	params := url.Values{}
	params.Set("workLocationCode", "domestic")
	params.Set("pageNum", "1")
	params.Set("positionNatureCode", "C001")
	params.Set("pageSize", "100")
	params.Set("recruitProject", "socialr")
	got := kuaishouCanonicalQuery(params)
	want := "pageNum=1&pageSize=100&positionNatureCode=C001&recruitProject=socialr&workLocationCode=domestic"
	if got != want {
		t.Fatalf("kuaishouCanonicalQuery() = %q, want %q", got, want)
	}

	params = url.Values{"a": {"b c", "a"}}
	if got := kuaishouCanonicalQuery(params); got != "a=a,b+c" {
		t.Fatalf("kuaishouCanonicalQuery(multi) = %q, want %q", got, "a=a,b+c")
	}
}

func TestPageTotal(t *testing.T) {
	cases := []struct {
		total    int
		pageSize int
		want     int
	}{
		{0, 100, 1},
		{721, 100, 8},
		{100, 10, 10},
		{1000000, 10, maxAdapterPages},
	}
	for _, test := range cases {
		if got := pageTotal(test.total, test.pageSize); got != test.want {
			t.Errorf("pageTotal(%d, %d) = %d, want %d", test.total, test.pageSize, got, test.want)
		}
	}
}

func TestDewuJobCategory(t *testing.T) {
	cases := []struct {
		name string
		job  dewuJob
		want string
	}{
		{
			name: "job function preferred",
			job: dewuJob{
				Title:       "童装童鞋商家运营",
				JobFunction: &dewuNamed{Name: "运营类"},
				JobCategory: &dewuNamed{Name: "互联网 / 电子 / 网游"},
			},
			want: "运营类",
		},
		{
			name: "title fallback for research center",
			job: dewuJob{
				Title:       "产品运营（AI方向）",
				JobFunction: &dewuNamed{Name: "商品研究中心"},
				JobCategory: &dewuNamed{Name: "互联网 / 电子 / 网游"},
			},
			want: "运营",
		},
		{
			name: "specific category fallback",
			job: dewuJob{
				Title:       "后端开发实习生",
				JobFunction: &dewuNamed{Name: "实习专区"},
				JobCategory: &dewuNamed{Name: "后端开发"},
			},
			want: "后端开发",
		},
		{
			name: "generic function preserved",
			job: dewuJob{
				Title:       "未知岗位标题",
				JobFunction: &dewuNamed{Name: "商品研究中心"},
				JobCategory: &dewuNamed{Name: "互联网 / 电子 / 网游"},
			},
			want: "商品研究中心",
		},
		{
			name: "empty",
			job:  dewuJob{Title: "未知岗位"},
			want: "其他",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := dewuJobCategory(test.job); got != test.want {
				t.Fatalf("dewuJobCategory() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestDefaultAdapters(t *testing.T) {
	adapters := DefaultAdapters()
	if len(adapters) != 20 {
		t.Fatalf("DefaultAdapters() returned %d adapters, want 20", len(adapters))
	}
	seen := make(map[string]bool, len(adapters))
	for _, source := range adapters {
		definition := source.Definition()
		if definition.ID == "" || definition.Name == "" {
			t.Fatalf("adapter has incomplete definition: %#v", definition)
		}
		if seen[definition.ID] {
			t.Fatalf("duplicate adapter id %q", definition.ID)
		}
		seen[definition.ID] = true
	}
	if seen["pdd"] {
		t.Fatal("DefaultAdapters() should not include pdd")
	}
}

func TestTencentIEGAdapter(t *testing.T) {
	source := NewTencentIEGAdapter()
	if source.Definition().ID != "tencent-ieg" {
		t.Fatalf("unexpected IEG id: %q", source.Definition().ID)
	}
	if source.bgID != "956" {
		t.Fatalf("unexpected IEG bg id: %q", source.bgID)
	}
}
