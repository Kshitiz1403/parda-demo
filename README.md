<h1 align="center">
  <img src="docs/hero.png" alt="Parda demo: an OpenTelemetry Collector redacting Indian PII from a payments company's logs and traces">
</h1>

A made-up payments company whose services leak Aadhaar numbers, PANs, card numbers, OTPs and tokens into their logs and traces, and [Parda](https://github.com/Kshitiz1403/parda) stopping it in the OpenTelemetry Collector. One `docker compose up` starts it with a Grafana dashboard.

<p><picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/before-after-dark.png">
  <img src="docs/before-after-light.png" alt="Four log lines from this demo, before and after Parda. In a JSON request body, the Aadhaar number becomes XXXX XXXX 5736, the OTP becomes [REDACTED:field] and the PAN becomes XXXXXX028A. A card number keeps only its last four digits, and a bearer token becomes [REDACTED:auth_header]. The line UPI txn 611074977669 settled is unchanged: a UPI reference, shaped like an Aadhaar number.">
</picture></p>

In one run of the end-to-end test, none of 733 leaked values got past Parda, all 154 UPI references stayed readable, and all 20 traces with an Aadhaar number in the URL were masked.

## Run it

You need Docker and about 5 GB of disk.

```
git clone https://github.com/Kshitiz1403/parda-demo && cd parda-demo
docker compose up --build
```

Open <http://localhost:3000>. The first start takes a few minutes, because it builds a Collector with Parda in it. The dashboard fills up within a minute after that. It runs in 1 GB of memory. All the data is fake.

## What you see

- **Where to fix it** names the service, the attribute and the kind of data for every leak. Parda counts these as it redacts, and the counts never hold a value.
- **The two log panels** show the same log lines. On the left is what a log store would keep without Parda, on the right what it keeps with it.
- **UPI references stay readable.** They have 12 digits, like an Aadhaar number, and 1 in 10 passes the Aadhaar checksum. Parda leaves them alone because the logs call them `UPI txn` and `rrn`.

[See the whole dashboard](docs/dashboard.png)

## Fix a leak

`kyc-api` logs every request body, a debug line that nobody removed. Turn it off and watch the service's line drop:

```
LOG_REQUEST_BODIES=false docker compose up -d kyc-api
```

![Leaks stopped per minute for three services. kyc-api's line falls from about 350 to about 100 at 02:28, when it stops logging request bodies.](docs/chart.png)

Its line doesn't reach zero. `kyc-api` also puts Aadhaar numbers in the URL it calls, which tracing records as `url.full`. The table shows that leak next.

![Grafana table of where to fix each leak: Aadhaar numbers in bank-gateway's url.query and kyc-api's url.full, and the OTP, Aadhaar number and PAN in kyc-api's http.request.body, each with what Parda did and how often.](docs/table.png)

## How it works

```mermaid
flowchart LR
  customers --> payments-api & kyc-api
  payments-api & kyc-api --> bank-gateway
  payments-api & kyc-api & bank-gateway -->|logs and traces| recv
  subgraph collector["OpenTelemetry Collector"]
    recv[receiver] --> parda --> exp[exporter]
    recv -->|"a copy, for the left panel"| exp
  end
  exp --> grafana["Grafana, Loki, Tempo, Prometheus"]
```

The services use ordinary OpenTelemetry and don't know about Parda. They send their logs and traces to one Collector, where Parda sits between the receiver and the exporter. From there everything goes to Grafana, with Loki, Tempo and Prometheus behind it. A second log pipeline, without Parda, feeds the left-hand panel; a real Collector wouldn't have it.

All of Parda's setup is in [collector/config.yaml](collector/config.yaml):

```yaml
processors:
  parda:
    keys:
      otp: redact
```

The leaks are the kind real services have, marked `LEAK` in [shop/services.go](shop/services.go):

| Service | Leak |
| :-- | :-- |
| `kyc-api` | logs request bodies with the Aadhaar number, PAN and OTP |
| `kyc-api` | sends the Aadhaar number in a URL, which ends up in the trace |
| `kyc-api` | names the PAN in a warning |
| `payments-api` | puts the card number in an error message |
| `payments-api` | dumps request headers, with the bearer token and cookie, when the bank fails |
| `bank-gateway` | names the Aadhaar number in a warning |

CI starts the whole demo on every change. It collects the leaked values from the left-hand logs and checks that none of them is in the right-hand logs or the traces.

## License

[Apache 2.0](LICENSE)
