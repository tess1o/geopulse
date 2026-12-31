-- Whether a user gave this address its name. A row with a user_id is only that user's copy: imports, city and country
-- rules and a new answer of the provider make copies too, with names nobody chose.
ALTER TABLE reverse_geocoding_location ADD COLUMN name_edited BOOLEAN NOT NULL DEFAULT FALSE;

-- For existing copies: named by the user when the shared address they were made from has another name. The same
-- provider, because an address looked up again with another one has another name as well.
UPDATE reverse_geocoding_location copy
SET name_edited = TRUE
WHERE copy.user_id IS NOT NULL
  AND EXISTS (SELECT 1 FROM reverse_geocoding_location original
              WHERE original.user_id IS NULL
                AND original.request_coordinates && copy.request_coordinates
                AND original.request_coordinates = copy.request_coordinates
                AND original.provider_name = copy.provider_name)
  AND NOT EXISTS (SELECT 1 FROM reverse_geocoding_location original
                  WHERE original.user_id IS NULL
                    AND original.request_coordinates && copy.request_coordinates
                    AND original.request_coordinates = copy.request_coordinates
                    AND original.provider_name = copy.provider_name
                    AND original.display_name = copy.display_name);
