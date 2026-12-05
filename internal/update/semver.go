package update

import (
	"strconv"
	"strings"
)

// Version 是一段可以比较的语义化版本号（只取 major.minor.patch 与预发布标签）。
//
// 之所以不引入 semver 库：需要的只有「谁更新」这一个判断，规则又足够简单，
// 自己写 40 行比多一个依赖更划算，也方便把 Gitee 上常见的
// "v1.2.3"、"1.2"、"" 这类不规范的 tag 一并兼容掉。
type Semver struct {
	Major, Minor, Patch int
	// Pre 是预发布标签（1.2.3-beta.1 里的 "beta.1"），空表示正式版。
	Pre string
}

// ParseSemver 解析版本号，允许：
//
//	"v1.2.3" / "V1.2.3" / "1.2.3" / "1.2" / "1" / "1.2.3-beta.1"
//
// 解析不出来时返回零值和 false，调用方按「不认识就当作旧版本」处理。
func ParseSemver(s string) (Semver, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Semver{}, false
	}
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")

	var v Semver
	// 先切掉预发布/构建元数据：1.2.3-beta.1+001 里的 "+001" 对比较无意义。
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	if i := strings.IndexByte(s, '-'); i >= 0 {
		v.Pre = s[i+1:]
		s = s[:i]
	}

	parts := strings.Split(s, ".")
	if len(parts) > 3 {
		return Semver{}, false
	}
	numbers := make([]int, 3)
	for i := range numbers {
		if i >= len(parts) || parts[i] == "" {
			numbers[i] = 0
			continue
		}
		n, err := strconv.Atoi(parts[i])
		if err != nil || n < 0 {
			return Semver{}, false
		}
		numbers[i] = n
	}
	v.Major, v.Minor, v.Patch = numbers[0], numbers[1], numbers[2]
	return v, true
}

// Clean 把 Gitee 上的 tag（"v1.2.3"）规整成版本号（"1.2.3"），
// 用于展示和写入 Release.Version。
func Clean(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	return s
}

// Compare 比较两个版本：a<b 返回 -1，a==b 返回 0，a>b 返回 1。
//
// 预发布规则遵循 semver 的直觉：1.2.3-beta < 1.2.3，
// 且 1.2.3-alpha < 1.2.3-beta（按字符串比较，够用且可预期）。
func Compare(a, b Semver) int {
	if c := cmpInt(a.Major, b.Major); c != 0 {
		return c
	}
	if c := cmpInt(a.Minor, b.Minor); c != 0 {
		return c
	}
	if c := cmpInt(a.Patch, b.Patch); c != 0 {
		return c
	}
	switch {
	case a.Pre == b.Pre:
		return 0
	case a.Pre == "": // 正式版 > 同号预发布版
		return 1
	case b.Pre == "":
		return -1
	case a.Pre < b.Pre:
		return -1
	default:
		return 1
	}
}

// Newer 判断 candidate 是否比 current 新。
// 任意一边解析失败时一律返回 false——宁可漏提示，也不要在版本号写错的情况下
// 让用户下载一个可能更旧的包把程序换掉。
func Newer(candidate, current string) bool {
	c, ok1 := ParseSemver(candidate)
	cur, ok2 := ParseSemver(current)
	if !ok1 || !ok2 {
		return false
	}
	return Compare(c, cur) > 0
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}
