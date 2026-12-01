# Linux: вправи

Доступ: `aws ssm start-session --target <id>` до bastion (`terraform output bastion_instance_id` у `infra/10-network`) або до db1/db2/mon1 (`terraform output nodes` у `infra/40-patroni`). Усе без SSH.

## 1. OOM-kill у cgroup
- Зламати: `sudo systemd-run --scope -p MemoryMax=100M stress-ng --vm 1 --vm-bytes 300M --timeout 30s`
- Очікуємо: процес вбито, `journalctl -k | grep -i oom` показує `Memory cgroup out of memory`.
- Виміряти: `systemctl show -p MemoryMax,MemoryCurrent <unit>`, лічильник `memory.events` (`oom_kill`) у `/sys/fs/cgroup/...`.
- Пояснити: cgroup OOM проти глобального OOM; чому под у K8s з `limits.memory` помирає саме так; що таке `oom_score_adj`.

## 2. Заповнений inode
- Зламати: `sudo mkdir /tmp/ino && cd /tmp/ino && for i in $(seq 1 200000); do :> f$i; done` на маленькому tmpfs: `sudo mount -t tmpfs -o nr_inodes=5000 tmpfs /mnt`.
- Очікуємо: `No space left on device` при вільних байтах.
- Виміряти: `df -h` проти `df -i`.
- Пояснити: чому `df` бреше про "місце", де ростуть дрібні файли (сесії, черги, кеші).

## 3. tcpdump на curl від DNS до TLS
- Команда: на db1 `sudo tcpdump -i any -nn 'port 53 or port 443' -w /tmp/c.pcap &` і `curl -sI https://example.com`.
- Очікуємо по порядку: DNS-запит A/AAAA, TCP SYN/SYN-ACK/ACK, TLS ClientHello, ServerHello, дані.
- Виміряти: час кожного етапу (`curl -w '%{time_namelookup} %{time_connect} %{time_appconnect} %{time_starttransfer}\n'`).
- Пояснити: з чого складається затримка першого байта; де сидить NAT і чому SYN може губитись.
