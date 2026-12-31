// Package mqtt receives messages from an MQTT broker.
package mqtt

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"

	"github.com/tess1o/geopulse/backend-go/internal/config"
)

// Listen calls handle for each message of a topic, one after the other, until ctx ends. It connects again whenever the
// connection is lost. The broker keeps messages meanwhile, because it knows the client by its name.
func Listen(ctx context.Context, cfg config.MQTT, client, topic string, handle func(topic string, message []byte)) error {
	if cfg.Host == "" {
		return errors.New("the address of the MQTT broker is not set")
	}
	const once = 1 // at least; a message is confirmed after it was handled
	o := paho.NewClientOptions().SetClientID(client).SetCleanSession(false).SetProtocolVersion(4).
		SetKeepAlive(time.Minute).SetConnectTimeout(30 * time.Second).SetOrderMatters(true).
		SetConnectRetry(true).SetConnectRetryInterval(5 * time.Second).SetAutoReconnect(true).SetMaxReconnectInterval(2 * time.Minute)
	address := cfg.Host + ":" + strconv.Itoa(cfg.Port)
	if cfg.TLS.Enabled {
		tls, err := tlsConfig(cfg)
		if err != nil {
			return fmt.Errorf("TLS of the MQTT broker: %w", err)
		}
		o.SetTLSConfig(tls).AddBroker("ssl://" + address)
	} else {
		o.AddBroker("tcp://" + address)
	}
	if cfg.Username != "" && cfg.Password != "" {
		o.SetUsername(cfg.Username).SetPassword(cfg.Password)
	}
	receive := func(_ paho.Client, m paho.Message) { handle(m.Topic(), m.Payload()) }
	o.SetDefaultPublishHandler(receive) // for what the broker has kept, which may arrive before the subscription
	o.SetOnConnectHandler(func(c paho.Client) {
		slog.Info("connected to the MQTT broker", "address", address)
		go func() { // a handler of this library must not wait
			if t := c.Subscribe(topic, once, receive); t.Wait() && t.Error() != nil {
				slog.Error("cannot subscribe at the MQTT broker", "error", t.Error())
			}
		}()
	})
	o.SetConnectionLostHandler(func(_ paho.Client, err error) { slog.Warn("connection to the MQTT broker lost", "error", err) })
	o.SetConnectionAttemptHandler(nil)
	c := paho.NewClient(o)
	c.Connect() // keeps trying
	<-ctx.Done()
	c.Disconnect(250)
	return nil
}
