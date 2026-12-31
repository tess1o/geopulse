package testkit

import (
	"os/exec"
	"strings"
	"testing"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"
)

// Broker is an MQTT broker everybody can use.
type Broker struct {
	Host, Port string

	t testing.TB
}

// StartBroker runs Mosquitto in a container until the test ends. With "go test -short" the test is skipped.
func StartBroker(t testing.TB) *Broker {
	t.Helper()
	if testing.Short() {
		t.Skip("needs an MQTT broker")
	}
	run := func(args ...string) string {
		out, err := exec.Command("docker", args...).Output()
		if err != nil {
			t.Fatalf("docker %s: %v", args[0], err)
		}
		return strings.TrimSpace(string(out))
	}
	id := run("run", "-d", "--rm", "-p", "127.0.0.1::1883", "eclipse-mosquitto:2.0.22", "mosquitto", "-c", "/mosquitto-no-auth.conf")
	t.Cleanup(func() { exec.Command("docker", "rm", "-f", id).Run() })
	address, _, _ := strings.Cut(run("port", id, "1883/tcp"), "\n")
	host, port, _ := strings.Cut(address, ":")
	return &Broker{host, port, t}
}

// Env lets the backend use the broker.
func (b *Broker) Env() Env {
	return Env{"GEOPULSE_MQTT_ENABLED": "true", "GEOPULSE_MQTT_BROKER_HOST": b.Host, "GEOPULSE_MQTT_BROKER_PORT": b.Port}
}

// Publish sends a message, which the broker keeps for those it knows.
func (b *Broker) Publish(topic, message string) {
	b.t.Helper()
	o := paho.NewClientOptions().AddBroker("tcp://" + b.Host + ":" + b.Port).SetClientID("publisher").SetConnectRetry(true).SetConnectRetryInterval(100 * time.Millisecond)
	c := paho.NewClient(o)
	defer c.Disconnect(100)
	for _, step := range []func() paho.Token{c.Connect, func() paho.Token { return c.Publish(topic, 1, false, message) }} {
		if done := step(); !done.WaitTimeout(10*time.Second) || done.Error() != nil {
			b.t.Fatalf("cannot publish: %v", done.Error())
		}
	}
}
