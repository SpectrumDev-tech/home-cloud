package config

import (
	"time"

	"github.com/ilyakaznacheev/cleanenv"
)

type Config struct {
	Server   ServerCfg   `yaml:"server"`
	Database DatabaseCfg `yaml:"database"`
	Storage  StorageCfg  `yaml:"storage"`
	Auth     AuthCfg     `yaml:"auth"`
}

type ServerCfg struct {
	Port         string        `yaml:"port" env-required:"true"`
	ReadTimeout  time.Duration `yaml:"read_timeout" env-default:"10s"`
	WriteTimeout time.Duration `yaml:"write_timeout" env-default:"60s"`
}

type DatabaseCfg struct {
	DSN string `yaml:"dsn" env:"DATABASE_DSN" env-required:"true"`
}

type StorageCfg struct {
	RootDir string `yaml:"root_dir" env:"STORAGE_ROOT_DIR" env-required:"true"`
}

type AuthCfg struct {
	JWTSecret  string        `yaml:"jwt_secret" env-required:"true"`
	AccessTTL  time.Duration `yaml:"access_ttl" env-default:"15m"`
	RefreshTTL time.Duration `yaml:"refresh_ttl" env-default:"720h"`
}

func MustLoad() *Config {
	var cfg Config

	if err := cleanenv.ReadConfig("local.yaml", &cfg); err != nil {
		panic(err)
	}
	return &cfg
}
