// Package deps pins module dependencies for tooling and build-time references.
package deps

import (
	_ "github.com/golang-jwt/jwt/v5"
	_ "github.com/google/uuid"
	_ "github.com/nats-io/nats.go"
	_ "github.com/spf13/cobra"
	_ "github.com/spf13/viper"
	_ "go.etcd.io/etcd/client/v3"
	_ "go.uber.org/zap"
	_ "gopkg.in/yaml.v3"
)
