package config

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"gopkg.in/yaml.v2"
)

type Config struct {
	Server             Server             `yaml:"server"`
	Vault              Vault              `yaml:"vault"`
	GoogleAuthConfig   GoogleAuthConfig   `yaml:"google_auth_config"`
	JWTConfig          JWTConfig          `yaml:"jwt_config"`
	Redis              Redis              `yaml:"redis"`
	AuthSessionConfig  AuthSessionConfig  `yaml:"auth_session_config"`
	WebConfig          WebConfig          `yaml:"web_config"`
	SatuSehatConfig    SatuSehatConfig    `yaml:"satusehat_config"`
	IdempotencyConfig  IdempotencyConfig  `yaml:"idempotency_config"`
	JourneyBoard       JourneyBoard       `yaml:"journey_board"`
}

type WebConfig struct {
	Host string `yaml:"host"`
}

type AuthSessionConfig struct {
	SessionKey string `yaml:"session_key"`
	Path       string `yaml:"path"`
	Domain     string `yaml:"domain"`
	WebUrl     string `yaml:"web_url"`
}

type Redis struct {
	Address         string `yaml:"address"`
	MaxIdle         int    `yaml:"max_idle"`
	MaxActive       int    `yaml:"max_active"`
	TimeOutInSecond int    `yaml:"time_out_in_second"`
}

type JWTConfig struct {
	DurationInMinutes           int `yaml:"duration_in_minutes"`
	RefreshTokenDurationInHours int `yaml:"refresh_token_duration_in_hours"`
}

type Server struct {
	Name    string `yaml:"name"`
	Host    string `yaml:"host"`
	Port    string `yaml:"port"`
	BaseURL string `yaml:"base_url"`
}

type VaultData struct {
	Data Vault `json:"data"`
}

type Vault struct {
	GoogleAuth    GoogleAuth       `json:"google_auth"`
	DBMaster      DBConfig         `json:"db_master"`
	DBSlave       DBConfig         `json:"db_slave"`
	JWTCredential JWTCredential    `json:"jwt_credential"`
	Redis         RedisCredentials `json:"redis_credentials"`
	SatuSehatAuth SatuSehatAuth    `json:"satusehat_auth"`
}

type RedisCredentials struct {
	AuthKey string `json:"auth_key"`
}

type JWTCredential struct {
	Secret string `json:"secret"`
}

type DBConfig struct {
	DSN string `json:"dsn"`
}

type DBMaster struct {
	Host       string `json:"host"`
	Port       string `json:"port"`
	Password   string `json:"password"`
	User       string `json:"user"`
	DBName     string `json:"dbname"`
	SSLMode    string `json:"disable"`
	SearchPath string `json:"search_path"`
}

type GoogleAuth struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	Key          string `json:"key"`
}

type GoogleAuthConfig struct {
	MaxAge           int    `yaml:"max_age"`
	IsProd           bool   `yaml:"is_prod"`
	CallbackURL      string `yaml:"callback_url"`
	HttpOnly         bool   `yaml:"http_only"`
	CookiePath       string `yaml:"cookie_path"`
	HomepageRedirect string `yaml:"homepage_redirect"`
}

type SatuSehatConfig struct {
	BaseURL        string `yaml:"base_url"`         // FHIR API base URL (sandbox or production)
	OAuth2URL      string `yaml:"oauth2_url"`       // OAuth2 token endpoint URL
	OrganizationID string `yaml:"organization_id"`  // IHS organization number from Master Sarana Index
	Enabled        bool   `yaml:"enabled"`          // Feature flag to enable/disable Satu Sehat integration
}

type IdempotencyConfig struct {
	TTLInSeconds int `yaml:"ttl_in_seconds"`
	PollWaitInMs int `yaml:"poll_wait_in_ms"`
	PollMaxInMs  int `yaml:"poll_max_in_ms"`
}

type JourneyBoard struct {
	MaxPerClinic int `yaml:"max_per_clinic"`
	// SqidsAlphabet is a secret: never log it. New does not validate it; boardid.New does.
	SqidsAlphabet string `yaml:"sqids_alphabet"`
}

type SatuSehatAuth struct {
	ClientID     string `json:"client_id"`     // Client ID from Kementerian Kesehatan
	ClientSecret string `json:"client_secret"` // Client Secret from Kementerian Kesehatan
}

const (
	defaultMaxBoardsPerClinic = 3
	envBoardSqidsAlphabet     = "JOURNEY_BOARD_SQIDS_ALPHABET"
)

func New(repoName string) (*Config, error) {
	dir, _ := os.Getwd()

	// Get environment from ENVIRONMENT variable, default to development
	env := os.Getenv("ENVIRONMENT")
	if env == "" {
		env = "development"
	}

	filename := fmt.Sprintf("files/etc/medilink/medilink.%s.yaml", env)

	f, err := os.Open(fmt.Sprintf("%s/%s", dir, filename))
	if err != nil {
		return nil, err
	}
	defer func() {
		if err := f.Close(); err != nil {
			fmt.Printf("Failed to close file: %s\n", err)
		}
	}()

	var cfg Config
	err = yaml.NewDecoder(f).Decode(&cfg)
	if err != nil {
		return nil, err
	}

	if cfg.JourneyBoard.MaxPerClinic <= 0 {
		cfg.JourneyBoard.MaxPerClinic = defaultMaxBoardsPerClinic
	}
	if alphabet := os.Getenv(envBoardSqidsAlphabet); alphabet != "" {
		cfg.JourneyBoard.SqidsAlphabet = alphabet
	}
	return &cfg, nil
}

func NewVault() (VaultData, error) {
	dir, _ := os.Getwd()

	// Get environment from ENVIRONMENT variable, default to development
	env := os.Getenv("ENVIRONMENT")
	if env == "" {
		env = "development"
	}

	filename := fmt.Sprintf("files/etc/configuration/medilink.%s.json", env)

	f, err := os.Open(fmt.Sprintf("%s/%s", dir, filename))
	if err != nil {
		return VaultData{}, err
	}
	defer func() {
		if err := f.Close(); err != nil {
			fmt.Printf("Failed to close file: %s\n", err)
		}
	}()

	byteValue, _ := io.ReadAll(f)

	var vaultData VaultData
	err = json.Unmarshal(byteValue, &vaultData)
	if err != nil {
		return VaultData{}, err
	}
	return vaultData, nil
}
