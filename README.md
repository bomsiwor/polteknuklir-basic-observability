# IoT Observability Starter Kit

This repository is designed for hands-on presentation and project, for quick lecture at Politeknik Teknologi Nuklir Indonesia. It demonstrates how **Observability** works in IoT system by monitoring some metrics and logs.

The tech stack may looks over-engineered, but it helps you learn how each part interacts and gives a complete view of the monitoring flow.

<pre> ```mermaid flowchart LR subgraph IoT["IoT Devices"] A1["Logs over HTTP"] A2["Metrics over MQTT"] end A1 -->|HTTP| B["Telegraf"] A2 -->|MQTT| C["HiveMQ Broker"] C -->|Forward Metrics| B B --> D["Loki (Logs)"] B --> E["Grafana (Metrics)"] D --> F["Grafana (Logs)"] E --> G["Visualization in Grafana"] F --> G ``` </pre>

## Pre-requisite

1. Docker should be installed on your local machine. We will rely on the [docker-compose.yaml](docker-compose.yml)
2. Git for version control
3. Editor
4. Browser
5. Golang

# Steps

## 1. Clone the repository

## 2. Start InfluxDB 3

Run InfluxDB 3 Core first & Generate admin token

```sh
docker-compose up -d influxdb3-core
docker-compose exec influxdb3-core influxdb3 create token --admin
```

## 3. Update .env file

Open [.env](.env) file and paste the token string for "INFLUXDB_TOKEN" environment variable.

## 4. Start the remaining services of the TIG Stack in Docker

Stop influxdb3-core container :

```sh
docker-compose down
```

Then start over all tools.

```sh
docker-compose up -d
```

## 5. Setup & View Grafana Dashboard

### Influx DB Datasource Connection

- Open localhost:3000 from your browser
- Login with credentials from .env (default: admin/admin)
- Add Data Source :
  - Type: InfluxDB
  - Language : SQL
  - Database: Paste the string value for INFLUXDB_BUCKET environment variable from your .env file
  - URL: <http://influxdb3-core:8181> for connecting to InfluxDB 3 Core
  - Database: Find this inside the .env file (bucket name is same as database name)
  - Token: Paste the string value for INFLUXDB_TOKEN environment variable from your .env file and toggle **Insecure Connection to ON**
- Add Data Visualization : Dashboards > Create Dashboard - Add Visualization > Select Data Source > InfluxDB_3_Core
- In the query 'builder' paste and run the following SQL query to see the visualization of the data collected via Telegraf, written to InfluxDB 3.

```sql
SELECT "cpu", "usage_user", "time" FROM "cpu" WHERE "time" >= $__timeFrom AND "time" <= $__timeTo AND "cpu" = 'cpu0'
```

### IoT Connection

- According to `telegraf.conf`, telegraf will subscribes any topic matching this pattern `metrics/*/*`
- Publish a topic using the designated format and send this following data :
  - humidity
  - ultrasonic
  - light
  - temperature
- Telegraf parse the message
- InfluxDB_3_Core automatically creates a proper DB Schema based on the input
- Add visualization for respective field from IoT

> You can customize the topic pattern and the values published within the topic through `telegraf.conf`

### Services and ports

| Service         | Ports                  |
| --------------- | ---------------------- |
| influxdb3-core  | 8181:8181              |
| telegraf        | —                      |
| grafana         | \${GRAFANA\_PORT from ENV}:3000 |
| loki            | 3100:3100              |
| mqtt (HiveMQ)   | 8080:8080, 1883:1883   |
| influx-explorer | 8888:80                |

## 6. Run simulator

In a case that you lack of IoT devices, you can run the device simulator by going to `simulator` directory and run following command :

```go
go run main.go
```

Adjust the port, topic, and data from the code.

## 7. Stopping the monitoring tools

### Stop Services

```sh
docker-compose down
```

### Stop and Remove Volumes (Destroys All Data & Cleans up space)

```sh
docker-compose down -v
```
