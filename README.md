# Parda demo

A small made-up payments company whose services leak personal data into their logs and traces, and [Parda](https://github.com/Kshitiz1403/parda) stopping it in the OpenTelemetry Collector.

![Dashboard with leaks by service and logs with and without Parda](docs/dashboard.png)

At 02:28 `kyc-api` stopped logging request bodies, and its line fell. What it still leaks is at the top of the table: Aadhaar numbers in URLs.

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

## Fix a leak

`kyc-api` logs every request body, a debug line that nobody removed. Turn it off and watch the service's line drop:

```
LOG_REQUEST_BODIES=false docker compose up -d kyc-api
```

Its line doesn't reach zero. `kyc-api` also puts Aadhaar numbers in the URL it calls, which tracing records as `url.full`. The table shows that leak next.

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

The services use ordinary OpenTelemetry and don't know about Parda. All of its setup is in [collector/config.yaml](collector/config.yaml):

```yaml
processors:
  parda:
    keys:
      otp: redact
```

The leaks are the kind real services have, marked `LEAK` in [shop/services.go](shop/services.go):

| Service | Leak |
| --- | --- |
| `kyc-api` | logs request bodies with the Aadhaar number, PAN and OTP |
| `kyc-api` | sends the Aadhaar number in a URL, which ends up in the trace |
| `kyc-api` | names the PAN in a warning |
| `payments-api` | puts the card number in an error message |
| `payments-api` | dumps request headers, with the bearer token and cookie, when the bank fails |
| `bank-gateway` | names the Aadhaar number in a warning |

CI starts the whole demo on every change. It collects the leaked values from the left-hand logs and checks that none of them is in the right-hand logs or the traces.

## License

[Apache 2.0](LICENSE)
