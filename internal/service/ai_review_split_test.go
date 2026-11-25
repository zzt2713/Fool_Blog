package service

import "testing"

func TestSplitAIReviewSections(t *testing.T) {
	cases := []struct{ in, want string }{
		{
			"**核心主题**：A。**写作亮点**：B。**改进建议**：C。",
			"**核心主题**：A。\n\n**写作亮点**：B。\n\n**改进建议**：C。",
		},
		{
			"**核心主题**：A。\n\n**写作亮点**：B。\n\n**改进建议**：C。",
			"**核心主题**：A。\n\n**写作亮点**：B。\n\n**改进建议**：C。",
		},
		{
			"**核心主题**：A。\n**写作亮点**：B。",
			"**核心主题**：A。\n\n**写作亮点**：B。",
		},
		{"没有加粗模块的一段话。", "没有加粗模块的一段话。"},
	}
	for i, c := range cases {
		if got := splitAIReviewSections(c.in); got != c.want {
			t.Errorf("case %d:\n got %q\nwant %q", i, got, c.want)
		}
	}
}
