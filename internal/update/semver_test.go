package update

import "testing"

func TestParseSemver(t *testing.T) {
	cases := []struct {
		in     string
		want   Semver
		wantOK bool
		name   string
	}{
		{"1.2.3", Semver{1, 2, 3, ""}, true, "普通版本"},
		{"v1.2.3", Semver{1, 2, 3, ""}, true, "带 v 前缀"},
		{"V2.0.0", Semver{2, 0, 0, ""}, true, "大写 V"},
		{"1.2", Semver{1, 2, 0, ""}, true, "缺 patch"},
		{"7", Semver{7, 0, 0, ""}, true, "只有 major"},
		{"1.2.3-beta.1", Semver{1, 2, 3, "beta.1"}, true, "预发布"},
		{"1.2.3+build.9", Semver{1, 2, 3, ""}, true, "去掉构建元数据"},
		{"", Semver{}, false, "空字符串"},
		{"abc", Semver{}, false, "非数字"},
		{"1.2.3.4", Semver{}, false, "段数过多"},
	}
	for _, c := range cases {
		got, ok := ParseSemver(c.in)
		if ok != c.wantOK {
			t.Fatalf("%s: ParseSemver(%q) ok=%v，期望 %v", c.name, c.in, ok, c.wantOK)
		}
		if ok && got != c.want {
			t.Fatalf("%s: ParseSemver(%q)=%+v，期望 %+v", c.name, c.in, got, c.want)
		}
	}
}

func TestClean(t *testing.T) {
	cases := map[string]string{
		"v1.2.3": "1.2.3",
		"V1.2.3": "1.2.3",
		"1.2.3":  "1.2.3",
		" v2.0":  "2.0",
	}
	for in, want := range cases {
		if got := Clean(in); got != want {
			t.Fatalf("Clean(%q)=%q，期望 %q", in, got, want)
		}
	}
}

func TestNewer(t *testing.T) {
	cases := []struct {
		candidate, current string
		want               bool
		why                string
	}{
		{"0.2.0", "0.1.0", true, "次版本更高"},
		{"v0.1.1", "0.1.0", true, "补丁号更高"},
		{"1.0.0", "0.9.9", true, "主版本更高"},
		{"0.1.0", "0.1.0", false, "完全相同"},
		{"0.1.0", "0.2.0", false, "比当前旧"},
		{"1.2.3-beta", "1.2.3", false, "预发布版不算更新"},
		{"1.2.3", "1.2.3-beta", true, "正式版覆盖预发布版"},
		{"1.2.3-alpha", "1.2.3-beta", false, "alpha 比 beta 旧"},
		{"garbage", "0.1.0", false, "解析失败不做更新"},
		{"0.2.0", "garbage", false, "当前版本解析失败也不动"},
	}
	for _, c := range cases {
		if got := Newer(c.candidate, c.current); got != c.want {
			t.Fatalf("Newer(%q, %q)=%v，期望 %v（%s）", c.candidate, c.current, got, c.want, c.why)
		}
	}
}
