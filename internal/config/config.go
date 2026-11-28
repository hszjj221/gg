package config

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hszjj221/gg/internal/media"
	"github.com/hszjj221/gg/internal/memory"
	"github.com/hszjj221/gg/internal/userprofile"
)

const (
	DefaultProvider  = "openai"
	DefaultBaseURL   = "https://api.openai.com/v1"
	DefaultModel     = "gpt-4.1"
	DefaultSelection = DefaultProvider + ":" + DefaultModel

	DefaultMaxPromptTokens  = 24000
	DefaultMaxOutputTokens  = 4096
	DefaultTailTurns        = 6
	DefaultSummaryMaxTokens = 1200
	DefaultMemoryMaxTokens  = 1200

	DefaultDailyLogTailTokens    = 500
	DefaultDailyLogRetentionDays = 90

	ProviderTypeOpenAICompatible = "openai-compatible"

	ProfileCoding   = "coding"
	ProfilePersonal = "personal"
)

type Options struct {
	Profile        string
	APIKey         string
	BaseURL        string
	Model          string
	SessionDir     string
	CWD            string
	HomeDir        string
	NoMemory       bool
	NoContextFiles bool
}

type ProviderConfig struct {
	Type    string `json:"type"`
	BaseURL string `json:"baseURL"`
	APIKey  string `json:"apiKey"`
	// APIKeyEnv names an environment variable holding the API key, so
	// secrets don't have to live in the config file. A literal APIKey
	// wins over APIKeyEnv when both are set.
	APIKeyEnv string         `json:"apiKeyEnv"`
	Compat    ProviderCompat `json:"compat,omitempty"`
	Models    []string       `json:"models"`
}

// ProviderCompat declares per-provider protocol quirks for the
// OpenAI-compatible adapter. When a quirk is set, the client sends the
// right request shape on the first attempt; when unset, gg probes the
// provider and falls back after a failed request, as before.
type ProviderCompat struct {
	// NoStreamUsage omits stream_options.include_usage: some endpoints
	// reject the parameter with a 400.
	NoStreamUsage bool `json:"noStreamUsage,omitempty"`
	// CompletionTokens sends max_completion_tokens instead of max_tokens,
	// required by some providers (e.g. the OpenAI o-series, some gateways).
	CompletionTokens bool `json:"completionTokens,omitempty"`
}

// wellKnownBaseURLs maps provider names to their canonical
// OpenAI-compatible endpoints. It is only consulted when a provider
// leaves baseURL empty; an explicit baseURL always wins.
var wellKnownBaseURLs = map[string]string{
	"openai":     "https://api.openai.com/v1",
	"deepseek":   "https://api.deepseek.com",
	"openrouter": "https://openrouter.ai/api/v1",
	"ollama":     "http://localhost:11434/v1",
	"lmstudio":   "http://localhost:1234/v1",
	"moonshot":   "https://api.moonshot.cn/v1",
}

type ContextConfig struct {
	MaxPromptTokens  int  `json:"maxPromptTokens"`
	MaxOutputTokens  int  `json:"maxOutputTokens"`
	TailTurns        int  `json:"tailTurns"`
	SummaryMaxTokens int  `json:"summaryMaxTokens"`
	AutoCompact      bool `json:"autoCompact"`
}

type MemoryConfig struct {
	Enabled               bool   `json:"enabled"`
	MaxPromptTokens       int    `json:"maxPromptTokens"`
	Dir                   string `json:"dir"`
	DailyLogTailTokens    int    `json:"dailyLogTailTokens"`
	DailyLogRetentionDays int    `json:"dailyLogRetentionDays"`
}

// ArtifactConfig locates the artifact store's persisted state.
type ArtifactConfig struct {
	Dir string
}

// LibraryConfig locates the user's file library.
type LibraryConfig struct {
	Dir string
}

// SchedulerConfig locates the scheduler's persisted state.
type SchedulerConfig struct {
	Dir string `json:"dir"`
}

// ConnectorConfig locates connector state and holds per-connector settings.
type ConnectorConfig struct {
	Dir string
	// Google holds the Google OAuth client credentials. They can also come
	// from --client-id/--client-secret flags or the GG_GOOGLE_CLIENT_ID /
	// GG_GOOGLE_CLIENT_SECRET environment variables.
	Google GoogleConnectorConfig
}

// GoogleConnectorConfig is the OAuth client for `gg connect google`.
type GoogleConnectorConfig struct {
	ClientID     string
	ClientSecret string
}

type Config struct {
	// Profile selects base identity, enabled capabilities, and tool defaults;
	// empty retains coding behavior.
	Profile string
	APIKey  string
	BaseURL string
	Model   string
	// Compat carries the selected provider's protocol quirks to the
	// OpenAI-compatible client.
	Compat ProviderCompat
	// EmbedBaseURL/EmbedAPIKey optionally override the chat provider's
	// endpoint for embeddings (used by `gg kb` and the kb_search tool).
	// Resolved from GG_EMBED_BASE_URL / GG_EMBED_API_KEY. EmbedAPIKey is
	// the raw env value; prefer Config.ResolveEmbedding, which routes the
	// dedicated key through the full auth chain (explicit value >
	// credentials.json "embed" > GG_EMBED_API_KEY > chat provider key).
	EmbedBaseURL string
	EmbedAPIKey  string
	// Media* optionally override the chat provider's endpoint for media
	// (image/TTS/STT). Resolved from GG_MEDIA_* env vars.
	MediaBaseURL    string
	MediaAPIKey     string
	MediaImageModel string
	MediaTTSModel   string
	MediaSTTModel   string
	// TelegramBotToken enables the Telegram channel in the daemon.
	// Resolved from GG_TELEGRAM_BOT_TOKEN.
	TelegramBotToken string
	// TelegramAllowChats restricts which chat IDs the bot answers.
	// Resolved from GG_TELEGRAM_ALLOW_CHATS (comma-separated integers).
	TelegramAllowChats []int64
	Provider           string
	ProviderType       string
	Selection          string
	Providers          map[string]ProviderConfig
	Context            ContextConfig
	Memory             MemoryConfig
	Scheduler          SchedulerConfig
	Artifacts          ArtifactConfig
	Library            LibraryConfig
	Connectors         ConnectorConfig
	// MemoryPath is the legacy single-file memory location (~/.gg/memory.md),
	// kept only for the one-time migration into Memory.Dir. New code uses
	// Memory.Dir.
	MemoryPath string
	// UserFile is the user profile path (~/.gg/USER.md).
	UserFile string
	// HomeDir is the resolved home directory (options.HomeDir or os.UserHomeDir).
	HomeDir        string
	SessionDir     string
	KBDir          string
	CWD            string
	NoContextFiles bool
	// BashSandbox opts the bash tool into an OS sandbox (bubblewrap on
	// Linux, sandbox-exec on macOS). Off by default. When the helper is
	// missing or cannot start, the command still runs and the tool output
	// says the sandbox was unavailable. The sandbox does not skip the bash
	// risk check, and a model decision to run does not disable the sandbox.
	BashSandbox bool
	// BashRisk is the optional Jev risk check for bash commands. Enabled
	// is true only when TYPESAFE_API_KEY is set in the environment. The
	// key itself is never stored on Config.
	BashRisk BashRiskConfig

	apiKeyOverride  string
	baseURLOverride string
}

// BashRiskConfig is the optional model risk check for bash commands.
// Thresholds are probabilities from Jev's needs_confirm noul.
// noul < RunBelow runs; noul > AskAbove asks; the closed interval in
// between keeps gg's existing confirmation policy.
type BashRiskConfig struct {
	// Enabled is true when TYPESAFE_API_KEY was non-empty at resolution.
	// The key is not retained.
	Enabled bool
	// Endpoint is the full systemone POST URL. TYPESAFE_API_URL overrides
	// the config file. It is not a secret. Userinfo is rejected.
	Endpoint string
	RunBelow float64
	AskAbove float64
	Timeout  time.Duration
}

type fileConfig struct {
	Default    string                    `json:"default"`
	Providers  map[string]ProviderConfig `json:"providers"`
	Context    contextFileConfig         `json:"context"`
	Memory     memoryFileConfig          `json:"memory"`
	Scheduler  schedulerFileConfig       `json:"scheduler"`
	Artifacts  dirFileConfig             `json:"artifacts"`
	Library    dirFileConfig             `json:"library"`
	Connectors connectorsFileConfig      `json:"connectors"`
	BashRisk   bashRiskFileConfig        `json:"bashRisk"`
}

// defaultBashRiskEndpoint matches tools.defaultJevEndpoint.
const defaultBashRiskEndpoint = "https://api.typesafe.ai/v1/systemone"

type bashRiskFileConfig struct {
	RunBelow  *float64 `json:"runBelow"`
	AskAbove  *float64 `json:"askAbove"`
	TimeoutMs *int     `json:"timeoutMs"`
	Endpoint  *string  `json:"endpoint"`
}

type contextFileConfig struct {
	MaxPromptTokens  *int  `json:"maxPromptTokens"`
	MaxOutputTokens  *int  `json:"maxOutputTokens"`
	TailTurns        *int  `json:"tailTurns"`
	SummaryMaxTokens *int  `json:"summaryMaxTokens"`
	AutoCompact      *bool `json:"autoCompact"`
}

type memoryFileConfig struct {
	Enabled               *bool   `json:"enabled"`
	MaxPromptTokens       *int    `json:"maxPromptTokens"`
	Dir                   *string `json:"dir"`
	DailyLogTailTokens    *int    `json:"dailyLogTailTokens"`
	DailyLogRetentionDays *int    `json:"dailyLogRetentionDays"`
}

type schedulerFileConfig struct {
	Dir *string `json:"dir"`
}

type connectorsFileConfig struct {
	Dir    *string                   `json:"dir"`
	Google googleConnectorFileConfig `json:"google"`
}

type googleConnectorFileConfig struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
}

// dirFileConfig is a generic {"dir": ...} file override for a state dir.
type dirFileConfig struct {
	Dir *string `json:"dir"`
}

func Resolve(options Options) (Config, error) {
	profile, err := ParseProfile(options.Profile)
	if err != nil {
		return Config{}, err
	}
	cwd := first(options.CWD, mustGetwd())
	home := resolveHomeDir(options.HomeDir)
	defaultSessionDir := filepath.Join(home, ".gg", "sessions")
	sessionDir := first(options.SessionDir, os.Getenv("GG_SESSION_DIR"), defaultSessionDir)

	cfgFile, found, err := loadFileConfig(filepath.Join(home, ".gg", "config.json"))
	if err != nil {
		return Config{}, err
	}
	if !found {
		cfgFile = legacyConfig()
	}
	if cfgFile.Default == "" {
		cfgFile.Default = DefaultSelection
	}
	if err := validateProviders(cfgFile.Providers); err != nil {
		return Config{}, err
	}
	contextConfig, err := resolveContextConfig(cfgFile.Context)
	if err != nil {
		return Config{}, err
	}
	memoryConfig, err := resolveMemoryConfig(home, cfgFile.Memory, options.NoMemory)
	if err != nil {
		return Config{}, err
	}

	bashRisk, err := resolveBashRisk(cfgFile.BashRisk)
	if err != nil {
		return Config{}, err
	}

	cfg := Config{
		Profile:            profile,
		Providers:          cfgFile.Providers,
		BashRisk:           bashRisk,
		Context:            contextConfig,
		Memory:             memoryConfig,
		MemoryPath:         filepath.Join(home, ".gg", "memory.md"),
		UserFile:           userprofile.DefaultPath(home),
		HomeDir:            home,
		SessionDir:         sessionDir,
		KBDir:              filepath.Join(home, ".gg", "kb"),
		Scheduler:          resolveSchedulerConfig(home, cfgFile.Scheduler),
		Artifacts:          ArtifactConfig{Dir: resolveStateDir(home, cfgFile.Artifacts.Dir, "artifacts")},
		Library:            LibraryConfig{Dir: resolveStateDir(home, cfgFile.Library.Dir, "library")},
		Connectors:         resolveConnectorConfig(home, cfgFile.Connectors),
		CWD:                cwd,
		NoContextFiles:     options.NoContextFiles,
		EmbedBaseURL:       os.Getenv("GG_EMBED_BASE_URL"),
		EmbedAPIKey:        os.Getenv("GG_EMBED_API_KEY"),
		MediaBaseURL:       os.Getenv("GG_MEDIA_BASE_URL"),
		MediaAPIKey:        os.Getenv("GG_MEDIA_API_KEY"),
		MediaImageModel:    os.Getenv("GG_MEDIA_IMAGE_MODEL"),
		MediaTTSModel:      os.Getenv("GG_MEDIA_TTS_MODEL"),
		MediaSTTModel:      os.Getenv("GG_MEDIA_STT_MODEL"),
		TelegramBotToken:   os.Getenv("GG_TELEGRAM_BOT_TOKEN"),
		TelegramAllowChats: parseInt64List(os.Getenv("GG_TELEGRAM_ALLOW_CHATS")),
		apiKeyOverride:     options.APIKey,
		baseURLOverride:    options.BaseURL,
	}
	return cfg.WithSelection(first(options.Model, cfgFile.Default))
}

// ParseProfile validates the runtime profile, defaulting an empty value to coding.
func ParseProfile(profile string) (string, error) {
	switch profile {
	case "", ProfileCoding:
		return ProfileCoding, nil
	case ProfilePersonal:
		return ProfilePersonal, nil
	default:
		return "", fmt.Errorf("unknown profile %q: profile must be coding or personal", profile)
	}
}

func (c Config) WithSelection(selection string) (Config, error) {
	providerName, model, err := ParseSelection(selection)
	if err != nil {
		return Config{}, err
	}
	provider, ok := c.Providers[providerName]
	if !ok {
		return Config{}, fmt.Errorf("unknown provider %q", providerName)
	}
	if provider.Type == "" {
		provider.Type = ProviderTypeOpenAICompatible
	}
	if provider.Type != ProviderTypeOpenAICompatible {
		return Config{}, fmt.Errorf("unsupported provider %q type %q", providerName, provider.Type)
	}
	if len(provider.Models) > 0 && !contains(provider.Models, model) {
		return Config{}, fmt.Errorf("unknown model %q for provider %q", model, providerName)
	}

	next := c
	next.Provider = providerName
	next.Model = model
	next.Selection = providerName + ":" + model
	next.ProviderType = provider.Type
	next.BaseURL = first(next.baseURLOverride, provider.BaseURL, wellKnownBaseURLs[strings.ToLower(providerName)], DefaultBaseURL)
	next.APIKey = AuthResolver{
		CLIOverride:     next.apiKeyOverride,
		CredentialsPath: filepath.Join(c.HomeDir, ".gg", CredentialsFileName),
	}.APIKey(providerName, provider)
	next.Compat = provider.Compat
	return next, nil
}

// MediaClientConfig maps the resolved configuration to the media client's
// inputs. The second result is false when no base URL is available, which
// means media tools and commands should be unavailable rather than built
// against an empty endpoint.
func (c Config) MediaClientConfig() (media.Config, bool) {
	baseURL := c.MediaBaseURL
	if baseURL == "" {
		baseURL = c.BaseURL
	}
	if baseURL == "" {
		return media.Config{}, false
	}
	apiKey := c.MediaAPIKey
	if apiKey == "" {
		apiKey = c.APIKey
	}
	return media.Config{
		BaseURL:    baseURL,
		APIKey:     apiKey,
		ImageModel: c.MediaImageModel,
		TTSModel:   c.MediaTTSModel,
		STTModel:   c.MediaSTTModel,
		Dir:        filepath.Join(c.HomeDir, ".gg", "media"),
	}, true
}

func (c Config) AvailableSelections() []string {
	var out []string
	for providerName, provider := range c.Providers {
		for _, model := range provider.Models {
			out = append(out, providerName+":"+model)
		}
		if len(provider.Models) == 0 && providerName == c.Provider && c.Model != "" {
			out = append(out, c.Selection)
		}
	}
	sort.Strings(out)
	return out
}

func ParseSelection(selection string) (provider, model string, err error) {
	selection = strings.TrimSpace(selection)
	before, after, ok := strings.Cut(selection, ":")
	if !ok || before == "" || after == "" {
		return "", "", fmt.Errorf("model selection must use provider:model")
	}
	return before, after, nil
}

func loadFileConfig(path string) (fileConfig, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return fileConfig{}, false, nil
		}
		return fileConfig{}, false, err
	}
	var cfg fileConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return fileConfig{}, false, fmt.Errorf("failed to parse %s: %w", path, err)
	}
	if cfg.Providers == nil {
		cfg.Providers = map[string]ProviderConfig{}
	}
	return cfg, true, nil
}

func legacyConfig() fileConfig {
	return fileConfig{
		Default: DefaultSelection,
		Providers: map[string]ProviderConfig{
			DefaultProvider: {
				Type:    ProviderTypeOpenAICompatible,
				BaseURL: first(os.Getenv("OPENAI_BASE_URL"), DefaultBaseURL),
				APIKey:  os.Getenv("OPENAI_API_KEY"),
			},
		},
	}
}

func resolveContextConfig(file contextFileConfig) (ContextConfig, error) {
	cfg := ContextConfig{
		MaxPromptTokens:  DefaultMaxPromptTokens,
		MaxOutputTokens:  DefaultMaxOutputTokens,
		TailTurns:        DefaultTailTurns,
		SummaryMaxTokens: DefaultSummaryMaxTokens,
		AutoCompact:      true,
	}
	if file.MaxPromptTokens != nil {
		cfg.MaxPromptTokens = *file.MaxPromptTokens
	}
	if file.MaxOutputTokens != nil {
		cfg.MaxOutputTokens = *file.MaxOutputTokens
	}
	if cfg.MaxOutputTokens <= 0 {
		return ContextConfig{}, fmt.Errorf("context.maxOutputTokens must be greater than 0")
	}
	if file.TailTurns != nil {
		cfg.TailTurns = *file.TailTurns
	}
	if file.SummaryMaxTokens != nil {
		cfg.SummaryMaxTokens = *file.SummaryMaxTokens
	}
	if file.AutoCompact != nil {
		cfg.AutoCompact = *file.AutoCompact
	}
	if cfg.MaxPromptTokens <= 0 {
		return ContextConfig{}, fmt.Errorf("context.maxPromptTokens must be greater than 0")
	}
	if cfg.TailTurns < 1 {
		return ContextConfig{}, fmt.Errorf("context.tailTurns must be at least 1")
	}
	if cfg.SummaryMaxTokens <= 0 {
		return ContextConfig{}, fmt.Errorf("context.summaryMaxTokens must be greater than 0")
	}
	return cfg, nil
}

// resolveStateDir locates a ~/.gg/<name> state dir, honoring an optional
// configured dir (~/ prefix supported).
func resolveStateDir(home string, configured *string, name string) string {
	dir := filepath.Join(home, ".gg", name)
	if configured != nil && strings.TrimSpace(*configured) != "" {
		dir = expandHome(home, *configured)
	}
	return dir
}

// resolveSchedulerConfig locates the scheduler state dir, defaulting to
// ~/.gg/scheduler. A configured dir supports the ~/ prefix like memory.dir.
func resolveSchedulerConfig(home string, file schedulerFileConfig) SchedulerConfig {
	return SchedulerConfig{Dir: resolveStateDir(home, file.Dir, "scheduler")}
}

// resolveConnectorConfig locates the connector state dir (~/.gg/connectors)
// and resolves the Google OAuth client credentials: explicit config file
// values lose to the GG_GOOGLE_CLIENT_ID / GG_GOOGLE_CLIENT_SECRET
// environment variables, which lose to --client-id/--client-secret flags
// (handled at the call site).
func resolveConnectorConfig(home string, file connectorsFileConfig) ConnectorConfig {
	return ConnectorConfig{
		Dir: resolveStateDir(home, file.Dir, "connectors"),
		Google: GoogleConnectorConfig{
			ClientID:     first(os.Getenv("GG_GOOGLE_CLIENT_ID"), file.Google.ClientID),
			ClientSecret: first(os.Getenv("GG_GOOGLE_CLIENT_SECRET"), file.Google.ClientSecret),
		},
	}
}

func resolveBashRisk(file bashRiskFileConfig) (BashRiskConfig, error) {
	cfg := BashRiskConfig{
		Enabled:  strings.TrimSpace(os.Getenv("TYPESAFE_API_KEY")) != "",
		Endpoint: defaultBashRiskEndpoint,
		RunBelow: 0.3,
		AskAbove: 0.7,
		Timeout:  2 * time.Second,
	}
	if file.RunBelow != nil {
		cfg.RunBelow = *file.RunBelow
	}
	if file.AskAbove != nil {
		cfg.AskAbove = *file.AskAbove
	}
	if cfg.RunBelow < 0 || cfg.AskAbove > 1 || cfg.RunBelow > cfg.AskAbove || cfg.AskAbove < 0 || cfg.RunBelow > 1 {
		return BashRiskConfig{}, fmt.Errorf("bashRisk thresholds must satisfy 0 <= runBelow <= askAbove <= 1")
	}
	if file.TimeoutMs != nil {
		if *file.TimeoutMs <= 0 {
			return BashRiskConfig{}, fmt.Errorf("bashRisk.timeoutMs must be greater than 0")
		}
		cfg.Timeout = time.Duration(*file.TimeoutMs) * time.Millisecond
	}
	if file.Endpoint != nil && strings.TrimSpace(*file.Endpoint) != "" {
		cfg.Endpoint = strings.TrimSpace(*file.Endpoint)
	}
	if env := strings.TrimSpace(os.Getenv("TYPESAFE_API_URL")); env != "" {
		cfg.Endpoint = env
	}
	u, err := url.Parse(cfg.Endpoint)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return BashRiskConfig{}, fmt.Errorf("bashRisk endpoint must be an http(s) URL")
	}
	if u.User != nil {
		return BashRiskConfig{}, fmt.Errorf("bashRisk endpoint must not include userinfo")
	}
	return cfg, nil
}

func resolveMemoryConfig(home string, file memoryFileConfig, disabledByCLI bool) (MemoryConfig, error) {
	cfg := MemoryConfig{
		Enabled:               true,
		MaxPromptTokens:       DefaultMemoryMaxTokens,
		Dir:                   memory.DefaultDir(home),
		DailyLogTailTokens:    DefaultDailyLogTailTokens,
		DailyLogRetentionDays: DefaultDailyLogRetentionDays,
	}
	if file.Enabled != nil {
		cfg.Enabled = *file.Enabled
	}
	if file.MaxPromptTokens != nil {
		cfg.MaxPromptTokens = *file.MaxPromptTokens
	}
	if file.Dir != nil {
		cfg.Dir = expandHome(home, *file.Dir)
	}
	if file.DailyLogTailTokens != nil {
		cfg.DailyLogTailTokens = *file.DailyLogTailTokens
	}
	if file.DailyLogRetentionDays != nil {
		cfg.DailyLogRetentionDays = *file.DailyLogRetentionDays
	}
	if disabledByCLI {
		cfg.Enabled = false
	}
	if cfg.MaxPromptTokens <= 0 {
		return MemoryConfig{}, fmt.Errorf("memory.maxPromptTokens must be greater than 0")
	}
	if cfg.DailyLogTailTokens < 0 {
		return MemoryConfig{}, fmt.Errorf("memory.dailyLogTailTokens must not be negative")
	}
	if cfg.DailyLogRetentionDays < 0 {
		return MemoryConfig{}, fmt.Errorf("memory.dailyLogRetentionDays must not be negative")
	}
	if strings.TrimSpace(cfg.Dir) == "" {
		return MemoryConfig{}, fmt.Errorf("memory.dir must not be empty")
	}
	return cfg, nil
}

func validateProviders(providers map[string]ProviderConfig) error {
	if len(providers) == 0 {
		return fmt.Errorf("config must define at least one provider")
	}
	for name := range providers {
		if name == "" {
			return fmt.Errorf("provider name cannot be empty")
		}
		if strings.Contains(name, ":") {
			return fmt.Errorf("provider name %q cannot contain ':'", name)
		}
	}
	return nil
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

// expandHome expands a leading "~/" in a configured path against home.
// Paths without the prefix are returned unchanged.
func expandHome(home, path string) string {
	if path == "~" {
		return home
	}
	if strings.HasPrefix(path, "~/") {
		return filepath.Join(home, strings.TrimPrefix(path, "~/"))
	}
	return path
}

func resolveHomeDir(homeDir string) string {
	if homeDir != "" {
		return homeDir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return home
}

func first(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// parseInt64List parses a comma-separated list of integers (e.g. Telegram
// chat IDs); malformed entries are skipped.
func parseInt64List(s string) []int64 {
	var out []int64
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if n, err := strconv.ParseInt(part, 10, 64); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func mustGetwd() string {
	wd, err := os.Getwd()
	if err != nil {
		return "."
	}
	return wd
}
