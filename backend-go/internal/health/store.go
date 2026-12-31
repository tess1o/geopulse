package health

import (
	"context"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

func (s *Store) succeeded(ctx context.Context, service Service, provider string) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO external_integration_health AS h (integration_type, provider_key, status, last_success_at, created_at, updated_at)
		VALUES (@service, @provider, 'HEALTHY', now(), now(), now())
		ON CONFLICT ON CONSTRAINT uq_external_integration_health_type_provider DO UPDATE
		SET status = 'HEALTHY', incident_started_at = NULL, last_success_at = now(), circuit_open_until = NULL, next_probe_at = NULL,
			last_error_code = NULL, last_error_message = NULL, failure_count = 0, updated_at = now()`,
		pg.Args{"service": service, "provider": provider})
	return err
}

// failed keeps the beginning of the incident while the status stays the same.
func (s *Store) failed(ctx context.Context, service Service, provider string, status Status, code, message string, until *time.Time) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO external_integration_health AS h (integration_type, provider_key, status, incident_started_at, last_failure_at,
			last_error_code, last_error_message, circuit_open_until, next_probe_at, failure_count, created_at, updated_at)
		VALUES (@service, @provider, @status, now(), now(), @code, nullif(@message, ''), @until, @until, 1, now(), now())
		ON CONFLICT ON CONSTRAINT uq_external_integration_health_type_provider DO UPDATE
		SET incident_started_at = CASE WHEN h.status = excluded.status AND h.incident_started_at IS NOT NULL THEN h.incident_started_at ELSE now() END,
			status = excluded.status, last_failure_at = now(), last_error_code = excluded.last_error_code,
			last_error_message = excluded.last_error_message, circuit_open_until = excluded.circuit_open_until, next_probe_at = excluded.next_probe_at,
			failure_count = h.failure_count + 1, updated_at = now()`,
		pg.Args{"service": service, "provider": provider, "status": status, "code": code, "message": message, "until": until})
	return err
}

// Of returns nil when the server was never asked.
func (s *Store) Of(ctx context.Context, service Service, provider string) (*State, error) {
	return pg.One[State](ctx, s.db, `
		SELECT integration_type AS service, provider_key AS provider, status, incident_started_at, last_success_at, last_failure_at, last_error_code, last_error_message,
			circuit_open_until AS blocked_until, next_probe_at, failure_count AS failures
		FROM external_integration_health WHERE integration_type = @service AND provider_key = @provider`, pg.Args{"service": service, "provider": provider})
}
