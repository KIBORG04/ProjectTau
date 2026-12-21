package errodb

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// DBConfig holds MySQL and optional SSH tunnel connection settings
// matching the remote_db section of config/online_stats.yaml.
type DBConfig struct {
	Host          string `yaml:"host"`
	Port          int    `yaml:"port"`
	User          string `yaml:"user"`
	Password      string `yaml:"password"`
	DBName        string `yaml:"dbname"`
	TLS           string `yaml:"tls"`
	SSHHost       string `yaml:"ssh_host"`
	SSHPort       int    `yaml:"ssh_port"`
	SSHUser       string `yaml:"ssh_user"`
	SSHPublicKey  string `yaml:"ssh_public_key"`
	SSHKnownHosts string `yaml:"ssh_known_hosts"`
	SSHHostKey    string `yaml:"ssh_host_key"`
}

// FileConfig wraps remote_db as stored in config/online_stats.yaml.
type FileConfig struct {
	RemoteDB DBConfig `yaml:"remote_db"`
}

// LoadDBConfig loads the remote_db configuration block from a YAML file.
func LoadDBConfig(path string) (*DBConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file %s: %w", path, err)
	}

	var fc FileConfig
	if err := yaml.Unmarshal(data, &fc); err != nil {
		return nil, fmt.Errorf("failed to parse config file %s: %w", path, err)
	}

	return &fc.RemoteDB, nil
}
