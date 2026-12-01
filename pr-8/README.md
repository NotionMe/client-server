# Media Pipeline: асинхронні черги та HLS-стрімінг

Практична робота №8. Конвеєр обробки відео: Producer → RabbitMQ → Worker Pool (ACK/NACK, DLX) → HLS-сервер на Go.

## Що реалізовано

**Рівень 1 — базовий**

- Go-модуль `media-pipeline`, пакет `model` із структурою `VideoTask` (`ID` UUID, `Filename`, `Resolution`, `CreatedAt`).
- `docker-compose.yml` з RabbitMQ 3 + management UI на `:15672`, healthcheck і persistent volume.
- Producer: durable-черга `video_tasks`, JSON-серіалізація, `amqp.Persistent`, publisher confirms.
- Worker: `Consume` з `autoAck=false`, ручний `msg.Ack(false)`, логування початку та завершення обробки.

**Рівень 2 — середній**

- Пул із 3 горутин-воркерів на спільному каналі доставки, `ch.Qos(prefetch, 0, false)` (за замовчуванням `prefetch = 3`).
- Graceful shutdown за `os.Interrupt` / `syscall.SIGTERM`: скасування контексту, `ch.Cancel`, `sync.WaitGroup`.
- HLS-контент у `hls/` (маніфест + 5 сегментів по 4 с) і скрипт `scripts/generate_hls.sh` для перегенерації з FFmpeg.
- HTTP-сервер `:8080` із власним MIME-middleware: `.m3u8 → application/vnd.apple.mpegurl` + `no-cache`, `.ts → video/MP2T` + `max-age=3600`, `Access-Control-Allow-Origin: *`.

**Рівень 3 — поглиблений**

- DLX `tasks_dlx` (direct), DLQ `video_tasks_dlq`, прив'язка ключем `dead_letter`; робоча черга оголошена з `x-dead-letter-exchange` і `x-dead-letter-routing-key`.
- Некоректний JSON або непідтримувана роздільна здатність → `msg.Nack(false, false)` → повідомлення зберігається в DLQ разом із заголовками `x-death`.
- `static/index.html` з hls.js (CDN), індикаторами стану/якості/кількості сегментів і журналом мережевих подій.

## Архітектура

```text
                 ┌────────────────────────────┐
  Producer ────► │ exchange: (default)        │
  (cmd/producer) │ queue: video_tasks ────────┼──► NACK(requeue=false)
                 │ args: x-dead-letter-*      │            │
                 └────────────┬───────────────┘            ▼
                              │ deliveries        ┌──────────────────┐
                              ▼                   │ tasks_dlx        │
                  ┌───────────────────────┐       │ (direct)         │
                  │ Worker Pool (3 gor.)  │       └────────┬─────────┘
                  │ QoS prefetch = 3      │                │ dead_letter
                  │ ACK / NACK / requeue  │                ▼
                  └───────────────────────┘     ┌─────────────────────┐
                                                │ video_tasks_dlq     │
                                                └─────────────────────┘

  Браузер ──► HTTP :8080 ──► /            static/index.html (hls.js)
                        └──► /hls/*.ts    video/MP2T, max-age=3600
                             /hls/*.m3u8  application/vnd.apple.mpegurl, no-cache
```

## Структура

```text
cmd/producer/main.go    публікація завдань (прапорці -count, -broken, -resolution)
cmd/worker/main.go      пул воркерів, ACK/NACK, DLX, graceful shutdown
cmd/server/main.go      HTTP-роздача HLS, MIME/CORS-заголовки, логування запитів
broker/broker.go        підключення до RabbitMQ та оголошення топології (DLX, DLQ)
model/task.go           VideoTask, валідація, підтримувані роздільні здатності
pipeline/pipeline.go    розбір повідомлення та імітація транскодування (без AMQP)
static/index.html       демонстраційний плеєр на hls.js
hls/                    playlist.m3u8 + segment_000..004.ts
scripts/generate_hls.sh генерація тестового кліпу та HLS-сегментів через FFmpeg
docker-compose.yml      RabbitMQ 3 + management
```

## Запуск

```bash
# 1. Брокер
docker compose up -d
# вебпанель: http://localhost:15672 (guest / guest)

# 2. Медіаконтент (уже є в репозиторії; перегенерувати — за потреби)
./scripts/generate_hls.sh 20

# 3. Воркер і продюсер
go run ./cmd/worker -workers 3 -prefetch 3 -work-time 1s
go run ./cmd/producer -count 6 -broken

# 4. HTTP-сервер і плеєр
go run ./cmd/server
# http://localhost:8080/         — плеєр
# http://localhost:8080/hls/playlist.m3u8 — для VLC
```

Адреса брокера задається прапорцем `-url` або змінною `RABBITMQ_URL` (типово `amqp://guest:guest@localhost:5672/`). `producer -broken` додатково публікує пошкоджений JSON і завдання з роздільністю `8k`, щоб продемонструвати DLQ.

## Результати роботи

Плеєр відтворює потік через hls.js; журнал показує послідовне завантаження сегментів:

![Демонстраційна сторінка HLS](docs/player.png)

Логи воркера (3 конкурентні горутини, ручні ACK, два NACK у DLX):

```text
[WORKER] Successfully connected. Declaring queues and DLX binding...
[WORKER] Starting Worker Pool with 3 concurrent goroutines (QoS Prefetch=3)...
[WORKER-3] Received task ID=326a56d0-f0a6-493e-a899-efb3a1b62c78 Filename="keynote.mp4" Res="1080p"
[WORKER-1] Received task ID=b89f7fe3-1409-4195-b608-d563722185c5 Filename="intro.mov" Res="1080p"
[WORKER-2] Received task ID=776c6863-0625-4c9f-ba88-01f1945c1a3e Filename="demo_reel.mkv" Res="1080p"
[WORKER-3] [DONE] Task ID=326a56d0-f0a6-493e-a899-efb3a1b62c78 processed successfully -> Sending ACK
...
[WORKER-3] [ERROR] Invalid task (delivery "bad-task-payload"): unmarshaling failed: unexpected end of JSON input -> sending NACK (requeue=false) to DLX
[WORKER-3] [ERROR] Invalid task (delivery "809a2cb8-4cae-4e4f-ae7d-f50120c4ceb1"): validation failed: unsupported resolution "8k", allowed: 480p, 720p, 1080p, 1440p, 2160p -> sending NACK (requeue=false) to DLX
```

Стан черг після прогону (6 валідних завдань — оброблено, 2 некоректні — у DLQ):

```text
video_tasks      -> messages: 0   ready: 0  unacked: 0
video_tasks_dlq  -> messages: 2   ready: 2  unacked: 0
```

Вміст DLQ збережено разом із причиною відхилення:

```json
{
  "routing_key": "dead_letter",
  "body": "{\"id\": \"bad-task-payload\", \"filename\":",
  "headers": {
    "x-first-death-reason": "rejected",
    "x-first-death-queue": "video_tasks",
    "x-death": [{"queue": "video_tasks", "reason": "rejected", "count": 1}]
  }
}
```

Логи HTTP-сервера (MIME-типи, кешування, обсяг):

```text
[HTTP] GET /hls/playlist.m3u8 200 OK Content-Type: application/vnd.apple.mpegurl [Bytes: 278]
[HTTP] GET /hls/segment_000.ts 200 OK Content-Type: video/MP2T [Bytes: 552344]
[HTTP] GET /hls/segment_001.ts 200 OK Content-Type: video/MP2T [Bytes: 541816]
[HTTP] GET /hls/segment_002.ts 200 OK Content-Type: video/MP2T [Bytes: 501208]
[HTTP] GET /hls/segment_003.ts 200 OK Content-Type: video/MP2T [Bytes: 515684]
[HTTP] GET /hls/segment_004.ts 200 OK Content-Type: video/MP2T [Bytes: 556856]
```

Заголовки маніфесту:

```text
$ curl -I http://localhost:8080/hls/playlist.m3u8
HTTP/1.1 200 OK
Accept-Ranges: bytes
Access-Control-Allow-Origin: *
Cache-Control: no-cache
Content-Type: application/vnd.apple.mpegurl
```

### Graceful shutdown без втрати повідомлень

SIGTERM під час обробки: активні завдання перериваються та повертаються в чергу, нові доставки припиняються.

```text
[WORKER-1] [WARN] Task ID=8f71ef3b-d309-4d95-b602-4434faba3dad interrupted: context canceled -> requeue
[WORKER] Shutdown signal received. Draining in-flight tasks, no new deliveries...
[WORKER-2] [WARN] Task ID=67d3a5d3-f854-4384-a4d7-7b6fb3bf7910 interrupted: context canceled -> requeue
[WORKER-3] [WARN] Task ID=eab12f05-5609-4008-98c7-b46e97d23165 interrupted: context canceled -> requeue
[WORKER] All workers stopped. Connection closed.

video_tasks -> messages: 9  ready: 9  unacked: 0  consumers: 0
```

Після повторного запуску всі 9 завдань оброблено, `video_tasks` = 0.

## Тести

```bash
go test ./...
```

Покрито: валідацію `VideoTask`, розбір коректних/пошкоджених повідомлень, скасування обробки контекстом, ACK/NACK-логіку воркера (через фейковий `amqp.Acknowledger`) та MIME/CORS/кеш-заголовки HTTP-сервера.

## Контрольні питання (коротко)

1. **Брокер проти RPC.** RPC зв'язує виклик із відповіддю в часі: клієнт чекає, сервіс мусить бути доступним. Брокер розриває цей зв'язок — producer лише публікує повідомлення, брокер зберігає його на диску, а consumer обробляє у власному темпі. Звідси буферизація піків, повторні спроби, горизонтальне масштабування споживачів і стійкість до падіння окремого сервісу.
2. **Типи exchange.** `direct` — точний збіг routing key (точкові маршрути, як DLX); `fanout` — копія в усі прив'язані черги (broadcast, інвалідація кешу); `topic` — шаблони `*`/`#` по ключу (`video.1080p.done`); `headers` — маршрутизація за заголовками замість ключа.
3. **Аварійне завершення до ACK.** Повідомлення лишається непідтвердженим; після розриву з'єднання RabbitMQ повертає його в чергу (`unacked → ready`) і віддає іншому споживачу. Це і є at-least-once: доставка гарантована, але можливі повтори, тому обробка має бути ідемпотентною.
4. **`prefetch count`.** Обмежує кількість непідтверджених доставок на споживача. Занадто велике значення — усі повідомлення осідають в одного воркера, інші простоюють, а пам'ять зростає; занадто мале (1) — воркер чекає на кожне повідомлення і пропускна здатність падає. Орієнтир — `prefetch ≈ кількість паралельних завдань у процесі`.
5. **DLX.** Коли повідомлення відхилене (`Nack`/`Reject` з `requeue=false`), прострочене (TTL) або перевищило ліміт черги, брокер публікує його в exchange, вказаний у `x-dead-letter-exchange`, із ключем `x-dead-letter-routing-key`. Так отруйні повідомлення не губляться й не блокують чергу: їх видно в DLQ, можна дослідити (`x-death`) і повернути в роботу після виправлення.
6. **Складові HLS.** Медіасегменти (`.ts`/`.m4s`) із короткими фрагментами відео та маніфест `.m3u8`, який задає порядок, тривалість і (у master-плейлисті) варіанти якості. Плеєр читає маніфест і завантажує сегменти поспіль, тому потік адаптується до швидкості мережі й не потребує спеціального стрімінгового сервера — достатньо звичайного HTTP.
7. **Кешування.** Назви сегментів унікальні й незмінні, тому їх можна кешувати надовго. Маніфест наживо змінюється (додаються нові сегменти, зсувається `EXT-X-MEDIA-SEQUENCE`), тому його кешування затримало б оновлення потоку; `no-cache` змушує плеєр перевіряти актуальність (умовні запити `If-Modified-Since` → `304`).
8. **Worker Pool.** Фіксована кількість горутин обмежує споживання пам'яті та кількість одночасних важких операцій, не створює лавину горутин при сплеску черги й дозволяє застосувати `prefetch`. Окрема горутина на кожне завдання дає неконтрольоване зростання ресурсів і не має природного механізму зворотного тиску.

## Примітка

Код використовує лише AMQP 0-9-1 через `github.com/rabbitmq/amqp091-go`, тому працює з `rabbitmq:3-management` з `docker-compose.yml` і з будь-яким сумісним брокером. Для скріншотів панелі керування RabbitMQ: `docker compose up -d` → http://localhost:15672 → вкладка **Queues** (`video_tasks`, `video_tasks_dlq`).
