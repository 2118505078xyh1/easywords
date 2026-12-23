package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/nsgo/nsgotest"
)

// shotDir 是截图输出目录，相对项目根目录，避免写死本机绝对路径。
const shotDir = "dist/shots"

func save(t *testing.T, app *nsgotest.App, name string) {
	t.Helper()
	png := app.CapturePNG()
	if len(png) == 0 {
		t.Skip("no pixels")
	}
	dir := shotDir
	// 允许用环境变量指定输出目录：`nsgo test -target` 会在临时目录里跑，
	// 相对路径的截图会被清掉，这时可用绝对目录取回。
	if d := os.Getenv("CARDGO_SHOT_DIR"); d != "" {
		dir = d
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), png, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestShot 是开发期截图工具：用 `nsgo test -target windows_x64 -run TestShot`
// 渲染真实像素到 shot_*.png，供人工/模型检查界面。默认跳过，避免进常规测试。
func TestShot(t *testing.T) {
	if os.Getenv("CARDGO_SHOT") == "" {
		t.Skip("set CARDGO_SHOT=1 and run with -target windows_x64")
	}
	app := nsgotest.Start(t, Root)
	app.Resize(390, 780)
	save(t, app, "shot_review.png")

	// 答错 → 反馈态
	app.Press("id:option-0")
	app.WaitFor("id:result", 1e9)
	save(t, app, "shot_feedback.png")

	// 详情分类切换：点一下「近义词」按钮后的样子。
	if app.Exists("id:detail-tab-synonyms") {
		app.Press("id:detail-tab-synonyms")
		save(t, app, "shot_feedback_tab.png")
	}

	// 答对 → 正确态
	app.Press("id:next")
	app.WaitFor("id:option-0", 1e9)
	app.Press("id:option-1")
	app.WaitFor("id:result", 1e9)
	save(t, app, "shot_correct.png")

	// 词书选择页
	app.Press("id:nav-books")
	save(t, app, "shot_books.png")
	app.Press("id:nav-review")

	// 统计/设置入口在首页顶部，进统计后要先回首页才能进设置。
	app.Press("id:nav-stats")
	save(t, app, "shot_stats.png")
	app.Press("id:nav-review")
	app.Press("id:nav-settings")
	save(t, app, "shot_settings.png")

	// 查词页
	app.Press("id:nav-lookup")
	app.WaitFor("id:lookup-input", 1e9)
	app.Type("id:lookup-input", "abandon")
	app.Press("id:lookup-run")
	app.WaitFor("id:lookup-item-0", 1e9)
	save(t, app, "shot_lookup.png")
}
