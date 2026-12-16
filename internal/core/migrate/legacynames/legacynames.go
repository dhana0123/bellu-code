// Package legacynames is the only Go package that may spell names from the
// upstream OpenCode fork. Everything else builds them from this package.
package legacynames

import "sort"

// EnvPrefix is the environment variable prefix of the legacy fork,
// including the trailing underscore.
const EnvPrefix = "OPENCODE_"

// BelluEnvPrefix is the environment variable prefix of Bellu Code.
const BelluEnvPrefix = "BELLU_"

// Folder, file and path names. The legacy project folders and config files
// all map to the Bellu names on the right-hand side.
const (
	legacyProjectDir     = ".open" + "code"
	legacyForkProjectDir = ".bellucode"

	// BelluProjectDir is the project folder of Bellu Code.
	BelluProjectDir = ".bellu"
	// BelluConfigName is the config file name without extension.
	BelluConfigName = "bellu"
	// BelluGlobalDirName is the folder name under the user config and data roots.
	BelluGlobalDirName = "bellu"
	// BelluSchemaURL is the `$schema` value that the printer writes.
	BelluSchemaURL = "https://belluai.com/schema/config.json"
)

// LegacyProjectDirs lists project folders that migrate to BelluProjectDir.
func LegacyProjectDirs() []string {
	return []string{legacyProjectDir, legacyForkProjectDir}
}

// ProjectDirs maps each legacy project folder name to BelluProjectDir.
func ProjectDirs() map[string]string {
	return map[string]string{
		legacyProjectDir:     BelluProjectDir,
		legacyForkProjectDir: BelluProjectDir,
	}
}

// ConfigFiles maps each legacy config file name to its Bellu name.
func ConfigFiles() map[string]string {
	return map[string]string{
		"open" + "code.json":  BelluConfigName + ".json",
		"open" + "code.jsonc": BelluConfigName + ".jsonc",
		"bellucode.json":      BelluConfigName + ".json",
		"bellucode.jsonc":     BelluConfigName + ".jsonc",
	}
}

// GlobalConfigDirName is the old fork folder under the user config root
// (`~/.config/bellucode`); it migrates to `~/.config/bellu`.
const GlobalConfigDirName = "bellucode"

// GlobalDataDirName is the old fork folder under the user data root
// (`~/.local/share/bellucode`); it migrates to `~/.local/share/bellu`.
const GlobalDataDirName = "bellucode"

// LegacyDatabaseName is the session database file inside the old fork data
// folder.
const LegacyDatabaseName = "bellucode.db"

// legacyEnvSuffixes lists legacy variable names without EnvPrefix. Each
// maps to BelluEnvPrefix + the same suffix, except where envRenames says
// otherwise.
var legacyEnvSuffixes = []string{
	"API_KEY",
	"CLIENT",
	"CONFIG",
	"CONFIG_CONTENT",
	"CONFIG_DIR",
	"CORS",
	"DB",
	"DISABLE_AUTOUPDATE",
	"DISABLE_CLAUDE_CODE",
	"DISABLE_CLAUDE_CODE_SKILLS",
	"DISABLE_FILEWATCHER",
	"DISABLE_FREE_MODELS",
	"DISABLE_MODELS_FETCH",
	"DISABLE_PROJECT_CONFIG",
	"FLAGS",
	"GIT_BASH_PATH",
	"HOSTNAME",
	"MODELS_PATH",
	"MODELS_URL",
	"PASSWORD",
	"PORT",
	"PRINT_LOGS",
	"SERVER_PASSWORD",
	"SERVER_USERNAME",
	"SHOW_TTFD",
	"TERMINAL",
	"WEB_DIST",
}

// envRenames holds legacy suffixes whose Bellu name is not the same suffix.
var envRenames = map[string]string{
	"SERVER_PASSWORD": "PASSWORD",
	"SERVER_USERNAME": "USERNAME",
}

// EnvNames returns the per-name table from each legacy variable to its Bellu
// variable. The caller owns the returned map.
func EnvNames() map[string]string {
	out := make(map[string]string, len(legacyEnvSuffixes))
	for _, s := range legacyEnvSuffixes {
		to := s
		if r, ok := envRenames[s]; ok {
			to = r
		}
		out[EnvPrefix+s] = BelluEnvPrefix + to
	}
	return out
}

// EnvLegacyNames returns the legacy variable names in sorted order.
func EnvLegacyNames() []string {
	m := EnvNames()
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// SchemaURLs lists the legacy `$schema` values that migrate to BelluSchemaURL.
func SchemaURLs() []string {
	return []string{
		"https://open" + "code.ai/config.json",
		"https://open" + "code.ai/config.schema.json",
		"https://bellucode.ai/config.json",
	}
}
