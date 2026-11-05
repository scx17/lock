package license

import (
	"errors"
	"os"
	"strings"
)

func MachineID() (string, error) {
	value, err := os.ReadFile("/etc/machine-id")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(string(value)) == "" {
		return "", errors.New("无法读取本机标识")
	}
	return MachineHash(string(value)), nil
}
