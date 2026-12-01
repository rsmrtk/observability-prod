# encrypted-bucket

S3-бакет із SSE-KMS (bucket key), повним public access block і опційним lifecycle.
Вхід: `bucket`, `kms_key_arn`, `expire_days`, `force_destroy`. Вихід: `name`, `arn`.
Тест: `terraform test` (mock-провайдер, без AWS).
