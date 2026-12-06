-- A failed health check stored the whole request error, which starts with
-- the request URL as Go quotes it: Get "https://nas/?apikey=...": dial tcp ...
-- The URL could hold a key or user name. Keep only the cause after it, as
-- checks store it now (utils.WithoutURL); other messages stay as they are.
UPDATE service_status_logs
SET error_message = regexp_replace(error_message, '^((Get|parse) "([^"\\]|\\.)*": )+', '')
WHERE error_message ~ '^(Get|parse) "([^"\\]|\\.)*": ';
