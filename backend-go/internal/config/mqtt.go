package config

// MQTT is the broker that phones with OwnTracks can send their points to.
type MQTT struct {
	Enabled  bool
	Host     string
	Port     int
	Username string
	Password string
	TLS      MQTTTLS
}

type MQTTTLS struct {
	Enabled      bool
	Protocol     string // the oldest version that is allowed, such as TLSv1.2
	TrustStore   KeyStore
	KeyStore     KeyStore
	SkipHostname bool // do not compare the name in the certificate
}

// KeyStore is a file with certificates in a format of Java. Without a path there is none.
type KeyStore struct{ Path, Password, Type string }

func (r *reader) mqtt() MQTT {
	return MQTT{
		Enabled:  r.enabled("GEOPULSE_MQTT_ENABLED", false),
		Host:     r.text("GEOPULSE_MQTT_BROKER_HOST", "geopulse-mosquitto"),
		Port:     r.number("GEOPULSE_MQTT_BROKER_PORT", 1883),
		Username: r.text("GEOPULSE_MQTT_USERNAME", "geopulse_mqtt_admin"),
		Password: r.text("GEOPULSE_MQTT_PASSWORD", "geopulse_mqtt_pass_123"),
		TLS: MQTTTLS{
			Enabled:  r.enabled("GEOPULSE_MQTT_TLS_ENABLED", false),
			Protocol: r.text("GEOPULSE_MQTT_TLS_PROTOCOL", "TLSv1.2"),
			TrustStore: KeyStore{
				Path:     r.text("GEOPULSE_MQTT_TLS_TRUSTSTORE_PATH", ""),
				Password: r.text("GEOPULSE_MQTT_TLS_TRUSTSTORE_PASSWORD", ""),
				Type:     r.text("GEOPULSE_MQTT_TLS_TRUSTSTORE_TYPE", "PKCS12"),
			},
			KeyStore: KeyStore{
				Path:     r.text("GEOPULSE_MQTT_TLS_KEYSTORE_PATH", ""),
				Password: r.text("GEOPULSE_MQTT_TLS_KEYSTORE_PASSWORD", ""),
				Type:     r.text("GEOPULSE_MQTT_TLS_KEYSTORE_TYPE", "PKCS12"),
			},
			SkipHostname: r.enabled("GEOPULSE_MQTT_TLS_INSECURE_SKIP_HOSTNAME_VERIFICATION", false),
		},
	}
}
