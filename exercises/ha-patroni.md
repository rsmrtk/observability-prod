# HA бази: Patroni і RDS

Стенд: db1, db2 (Postgres+Patroni+etcd), mon1 (третій член etcd і HAProxy). Підйом: `make patroni`.
Точка входу клієнта: HAProxy на mon1, порт 5000 (primary), 5001 (replicas).

## 1. Вбити primary, виміряти RTO
- Зламати: з bastion у циклі писати через HAProxy `while true; do psql -h <mon1-ip> -p 5000 -U app -c "insert into probe values (now())"; sleep 0.2; done`, потім на primary `sudo systemctl kill -s KILL patroni` і `sudo pkill -9 postgres`.
- Очікуємо: помилки записів доти, доки Patroni не обере нового лідера (орієнтир `ttl 30`, `loop_wait 10`).
- Виміряти: час від останнього успішного запису до першого нового. Порівняти з `ttl` у `patronictl show-config`.
- Пояснити: з чого складається RTO (ttl, loop_wait, health-check HAProxy `inter 2s fall 3`); RPO при асинхронній реплікації.

## 2. Вбити DCS (етcd)
- Зламати: зупинити etcd на двох із трьох вузлів (`sudo systemctl stop etcd`).
- Очікуємо: втрата кворуму, Patroni на primary переходить у read-only (демоція), бо не може оновити leader key.
- Виміряти: `patronictl list`, час до демоції, поведінка запису.
- Пояснити: чому primary сам себе демотує без DCS (запобігання split-brain) і чому 2 etcd-вузли гірші за 3.

## 3. Rewind після повернення старого primary
- Повернути вбитий вузол, дивитись `pg_rewind` у логах Patroni, `patronictl list` (Timeline, Lag).
- Пояснити: нова timeline, чому потрібен `wal_log_hints`/checksums.

## 4. RDS Multi-AZ failover
- Увімкнути: `cd infra/20-data && terraform apply -var db_multi_az=true` (подвоює вартість RDS, вимкнути після вправи).
- Зламати: `aws rds reboot-db-instance --db-instance-identifier prod-sim --force-failover`.
- Виміряти: тривалість недоступності за циклом запису, зміна AZ у `describe-db-instances`.
- Пояснити: DNS-ендпоінт той самий; чому клієнти з кешем DNS і пулом з'єднань відчувають довший простій.
