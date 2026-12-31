package poi

import (
	"context"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct{ db pg.DB }

const provider = "WIKIDATA"

func (s store) known(ctx context.Context, key string) (known bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM poi_area_query WHERE area_hash = @key AND expires_at > now())`, pg.Args{"key": key}).Scan(&known)
	return known, err
}

func (s store) saveArea(ctx context.Context, key string, count int, until time.Time) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO poi_area_query (area_hash, poi_count, fetched_at, expires_at) VALUES (@key, @count, now(), @until)
		ON CONFLICT (area_hash) DO UPDATE SET poi_count = excluded.poi_count, fetched_at = now(), expires_at = excluded.expires_at`,
		pg.Args{"key": key, "count": count, "until": until})
	return err
}

func (s store) savePlace(ctx context.Context, c *candidate, until time.Time) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO poi_cache (provider, external_id, name, description, latitude, longitude, image_file, fetched_at, expires_at)
		VALUES (@provider, left(@id, 80), left(@name, 400), nullif(left(@description, 1000), ''), @lat, @lon, @file, now(), @until)
		ON CONFLICT (provider, external_id) DO UPDATE SET name = excluded.name, description = excluded.description, latitude = excluded.latitude,
			longitude = excluded.longitude, image_file = excluded.image_file, fetched_at = now(), expires_at = excluded.expires_at`,
		pg.Args{"provider": provider, "id": c.id, "name": c.name, "description": c.description, "lat": c.lat, "lon": c.lon, "file": c.imageFile, "until": until})
	return err
}

// near returns the places in a circle, the nearest first. The area is the square around it, for which there is an index.
func (s store) near(ctx context.Context, a area, lat, lon float64, meters, most int) ([]Place, error) {
	return pg.List[Place](ctx, s.db, `
		SELECT id, external_id, name, description, latitude, longitude, image_file FROM (
			SELECT *, st_distancesphere(st_makepoint(longitude, latitude), st_makepoint(@lon, @lat)) AS distance FROM poi_cache
			WHERE latitude BETWEEN @south AND @north AND longitude BETWEEN @west AND @east AND expires_at > now()) p
		WHERE distance <= @meters ORDER BY distance, id LIMIT @most`,
		pg.Args{"lat": lat, "lon": lon, "south": a.south, "north": a.north, "west": a.west, "east": a.east, "meters": meters, "most": most})
}

// imageFile returns "" for a place without a photo and for an unknown one.
func (s store) imageFile(ctx context.Context, id int64) (file string, err error) {
	err = s.db.QueryRow(ctx, `SELECT coalesce((SELECT image_file FROM poi_cache WHERE id = @id), '')`, pg.Args{"id": id}).Scan(&file)
	return file, err
}

func (s store) image(ctx context.Context, key string) (*Image, error) {
	return pg.One[Image](ctx, s.db, `
		SELECT content_type, image_bytes AS bytes, coalesce(author, '') AS author, coalesce(license_name, '') AS license, coalesce(license_url, '') AS license_url,
			coalesce(file_page_url, '') AS page FROM poi_image_cache WHERE image_key = @key AND expires_at > now()`, pg.Args{"key": key})
}

func (s store) saveImage(ctx context.Context, key, file, address string, i *Image, until time.Time) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO poi_image_cache (image_key, file_name, remote_url, file_page_url, content_type, content_length, image_bytes, author, license_name, license_url, fetched_at, expires_at)
		VALUES (@key, @file, @address, nullif(@page, ''), @type, @length, @bytes, nullif(left(@author, 300), ''), left(@license, 120), nullif(@licenseURL, ''), now(), @until)
		ON CONFLICT (image_key) DO UPDATE SET remote_url = excluded.remote_url, file_page_url = excluded.file_page_url, content_type = excluded.content_type,
			content_length = excluded.content_length, image_bytes = excluded.image_bytes, author = excluded.author, license_name = excluded.license_name,
			license_url = excluded.license_url, fetched_at = now(), expires_at = excluded.expires_at`,
		pg.Args{"key": key, "file": file, "address": address, "page": i.Page, "type": i.ContentType, "length": len(i.Bytes), "bytes": i.Bytes, "author": i.Author, "license": i.License,
			"licenseURL": i.LicenseURL, "until": until})
	return err
}

func (s store) deleteOld(ctx context.Context) error {
	for _, sql := range []string{`DELETE FROM poi_area_query WHERE expires_at < now()`, `DELETE FROM poi_cache WHERE expires_at < now()`, `DELETE FROM poi_image_cache WHERE expires_at < now()`} {
		if _, err := s.db.Exec(ctx, sql); err != nil {
			return err
		}
	}
	return nil
}
