package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// 存档迁移：应用改过 app id（dev.nsgo.cardgo → dev.nsgo.easywords），
// 而 NSGo 的数据目录是「平台根目录/<app id>」，于是改 id 等于换了一个空目录，
// 之前背过的进度会"消失"。
//
// 这里在启动时把旧目录的存档搬到新目录：读出旧 storage.json 的每个条目，
// 写进新目录的 storage.json，再把旧目录改名留档（不直接删，万一搬错了还能救）。
//
// 只在「新目录还没有存档、旧目录有」时搬，因此重复启动是安全的。

// legacyAppIDs 是历史用过的 app id，新的排在前面。
var legacyAppIDs = []string{"dev.nsgo.cardgo"}

// storageFileName 是 NSGo 在数据目录里放存档的文件名。
const storageFileName = "storage.json"

// migrateLegacyStorage 把旧 app id 的存档搬到当前数据目录。
//
// dataDir 是当前应用的数据目录（cx.DataDir()）。它返回搬过去的条目数；
// 没有可搬的旧存档时返回 0，不报错——迁移失败不该挡住应用启动。
func migrateLegacyStorage(dataDir string) int {
	if dataDir == "" {
		return 0
	}
	// 新目录已有存档：说明已经迁过了（或用户有别的数据），不动。
	if _, err := os.Stat(filepath.Join(dataDir, storageFileName)); err == nil {
		return 0
	}
	for _, id := range legacyAppIDs {
		old := legacyDataDir(dataDir, id)
		if old == "" {
			continue
		}
		entries, err := readStorageFile(filepath.Join(old, storageFileName))
		if err != nil || len(entries) == 0 {
			continue
		}
		if err := writeStorageFile(filepath.Join(dataDir, storageFileName), entries); err != nil {
			continue
		}
		// 旧目录改名留档，而不是删掉：搬错了还能从这里找回。
		_ = os.Rename(old, old+".migrated")
		return len(entries)
	}
	return 0
}

// legacyDataDir 由当前数据目录推出旧 app id 的目录。
// 数据目录的最后一段就是 app id，所以把最后一段换掉即可。
func legacyDataDir(dataDir, legacyID string) string {
	dir := filepath.Clean(dataDir)
	parent := filepath.Dir(dir)
	if parent == dir {
		return ""
	}
	old := filepath.Join(parent, legacyID)
	if old == dir {
		return ""
	}
	if _, err := os.Stat(old); err != nil {
		return ""
	}
	return old
}

// readStorageFile 读 NSGo 的存档文件，返回它的条目表。
func readStorageFile(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var entries map[string]string
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}

// writeStorageFile 把条目表写成 NSGo 的存档文件。
// 先写临时文件再改名，避免中途崩溃留下半个文件。
func writeStorageFile(path string, entries map[string]string) error {
	data, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".migrating"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// decodeAppData 解析存档正文，供迁移校验与诊断使用。
//
// core.Persisted 写的存档带一层信封 {"version":N,"value":T}，
// 这里两种形态都认：带信封的取 value，不带的直接解。
func decodeAppData(raw string) (AppData, error) {
	var envelope struct {
		Version int             `json:"version"`
		Value   json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal([]byte(raw), &envelope); err == nil && len(envelope.Value) > 0 {
		var d AppData
		if err := json.Unmarshal(envelope.Value, &d); err != nil {
			return AppData{}, err
		}
		return d, nil
	}
	var d AppData
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		return AppData{}, err
	}
	return d, nil
}
