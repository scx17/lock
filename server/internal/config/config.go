package config

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
)

type Config struct {
	Listen            string `json:"listen"`
	DataDir           string `json:"dataDir"`
	TLSCert           string `json:"tlsCert,omitempty"`
	TLSKey            string `json:"tlsKey,omitempty"`
	TizhuangKey       string `json:"tizhuangKeyFile,omitempty"`
	LicensePrivateKey string `json:"licensePrivateKeyFile,omitempty"`
	ImportEnabled     bool   `json:"importEnabled"`
}

func Defaults() Config {
	base, err := os.UserConfigDir()
	if err != nil {
		base = "."
	}
	executable, _ := os.Executable()
	return Config{
		Listen: "127.0.0.1:8765", DataDir: filepath.Join(base, "QuizLock", "server"),
		TizhuangKey: filepath.Join(filepath.Dir(executable), "tizhuang-api-key.txt"), ImportEnabled: true,
	}
}

func Load(args []string) (Config, error) {
	cfg := Defaults()
	// 先读取配置文件，再让命令行中明确指定的参数覆盖它。
	for i, arg := range args {
		var filename string
		if arg == "--config" && i+1 < len(args) {
			filename = args[i+1]
		} else if len(arg) > 9 && arg[:9] == "--config=" {
			filename = arg[9:]
		}
		if filename != "" {
			file, err := os.Open(filename)
			if err != nil {
				return cfg, fmt.Errorf("读取配置失败: %w", err)
			}
			decoder := json.NewDecoder(file)
			decoder.DisallowUnknownFields()
			err = decoder.Decode(&cfg)
			file.Close()
			if err != nil {
				return cfg, fmt.Errorf("配置格式错误: %w", err)
			}
			absolute, err := filepath.Abs(filename)
			if err != nil {
				return cfg, err
			}
			for _, path := range []*string{&cfg.DataDir, &cfg.TLSCert, &cfg.TLSKey, &cfg.TizhuangKey, &cfg.LicensePrivateKey} {
				if *path != "" && !filepath.IsAbs(*path) {
					*path = filepath.Join(filepath.Dir(absolute), *path)
				}
			}
			break
		}
	}
	flags := flag.NewFlagSet("quizlock-server", flag.ContinueOnError)
	var ignored string
	flags.StringVar(&ignored, "config", "", "JSON 配置文件")
	flags.StringVar(&cfg.Listen, "listen", cfg.Listen, "HTTP 监听地址")
	flags.StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, "私有数据目录")
	flags.StringVar(&cfg.TLSCert, "tls-cert", cfg.TLSCert, "HTTPS 证书")
	flags.StringVar(&cfg.TLSKey, "tls-key", cfg.TLSKey, "HTTPS 私钥")
	flags.StringVar(&cfg.TizhuangKey, "tizhuang-key-file", cfg.TizhuangKey, "题源 Key 文件路径")
	flags.StringVar(&cfg.LicensePrivateKey, "license-private-key-file", cfg.LicensePrivateKey, "授权签发私钥路径，留空只核验授权")
	flags.BoolVar(&cfg.ImportEnabled, "import-enabled", cfg.ImportEnabled, "启用每日免费额度采集")
	if err := flags.Parse(args); err != nil {
		return cfg, err
	}
	if flags.NArg() != 0 {
		return cfg, errors.New("存在无法识别的位置参数")
	}
	return cfg, cfg.Validate()
}

func (c *Config) Validate() error {
	host, _, err := net.SplitHostPort(c.Listen)
	if err != nil {
		return errors.New("监听地址必须包含主机和端口")
	}
	if (c.TLSCert == "") != (c.TLSKey == "") {
		return errors.New("HTTPS 证书和私钥必须同时配置")
	}
	if c.TLSCert == "" && host != "localhost" && !net.ParseIP(host).IsLoopback() {
		return errors.New("跨机监听必须配置 HTTPS 证书和私钥")
	}
	if c.DataDir == "" {
		return errors.New("数据目录不能为空")
	}
	for _, path := range []*string{&c.DataDir, &c.TLSCert, &c.TLSKey, &c.TizhuangKey, &c.LicensePrivateKey} {
		if *path != "" {
			*path, err = filepath.Abs(*path)
			if err != nil {
				return err
			}
		}
	}
	return nil
}
