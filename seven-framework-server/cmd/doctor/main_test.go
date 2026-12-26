package main

import (
	"bytes"
	"net"
	"strings"
	"testing"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/config"
)

func TestDoctorReportsOccupiedPortAndRedactsConnectionErrors(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	var cfg config.Config
	cfg.Server.Host = "127.0.0.1"
	cfg.Server.Port = listener.Addr().(*net.TCPAddr).Port
	cfg.Datasource.Driver = "mysql"
	cfg.Datasource.MySQL.Enabled = true
	cfg.Datasource.MySQL.DSN = "invalid-secret"
	cfg.RabbitMQ.URL = "invalid-secret"
	var out bytes.Buffer
	if check(cfg, &out) {
		t.Fatal("unexpected success")
	}
	for _, want := range []string{"✗ API port", "✗ Database mysql"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %s in %s", want, out.String())
		}
	}
	for _, unwanted := range []string{"invalid-secret", "Redis", "RabbitMQ"} {
		if strings.Contains(out.String(), unwanted) {
			t.Errorf("unexpected diagnostic %q", unwanted)
		}
	}
}
