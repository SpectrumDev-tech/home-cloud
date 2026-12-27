package config

import (
	"time"

	"github.com/ilyakaznacheev/cleanenv"
)

type Config struct {
	Server   ServerCfg   `yaml:"server"`
	Database DatabaseCfg `yaml:"database"`
	Storage  StorageCfg  `yaml:"storage"`
}

type ServerCfg struct {
	Port         string        `yaml:"port" env-required:"true"`
	ReadTimeout  time.Duration `yaml:"read_timeout" env-default:"10s"`
	WriteTimeout time.Duration `yaml:"write_timeout" env-default:"60s"`
}

type DatabaseCfg struct {
	DSN string `yaml:"dsn" env-required:"true"`
}

type StorageCfg struct {
	RootDir string `yaml:"root_dir" env-required:"true"`
}

func MustLoad() *Config {
	var cfg Config

	if err := cleanenv.ReadConfig("config.yaml", &cfg); err != nil {
		panic(err)
	}
	return &cfg
}
