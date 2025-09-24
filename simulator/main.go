package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"math/rand"
	"net/http"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

// Configuration
const (
	DEVICE_ID     = "simulator_001"
	LOCATION      = "greenhouse_a"
	MQTT_BROKER   = "tcp://localhost:1883"
	LOKI_URL      = "http://localhost:3100/loki/api/v1/push"
	METRICS_TOPIC = "metrics"
	LOGS_TOPIC    = "logs"
)

// Sensor data structures
type SensorReading struct {
	Timestamp time.Time `json:"timestamp"`
	DeviceID  string    `json:"device_id"`
	Location  string    `json:"location"`
}

type MetricsPayload struct {
	SensorReading
	Ultrasonic float64 `json:"ultrasonic_distance_cm"`
	Light      float64 `json:"light_level_lux"`
	Humidity   float64 `json:"humidity_percent"`
}

type LogEvent struct {
	Timestamp time.Time `json:"timestamp"`
	Level     string    `json:"level"`
	Category  string    `json:"category"`
	Message   string    `json:"message"`
	DeviceID  string    `json:"device_id"`
	Location  string    `json:"location"`
	Context   string    `json:"context,omitempty"`
	FreeHeap  int       `json:"free_heap"`
	Uptime    int64     `json:"uptime"`
}

type LokiStream struct {
	Stream map[string]string `json:"stream"`
	Values [][]string        `json:"values"`
}

type LokiPayload struct {
	Streams []LokiStream `json:"streams"`
}

// Simulator state
type SensorSimulator struct {
	mqttClient mqtt.Client
	httpClient *http.Client
	startTime  time.Time

	// Sensor states
	ultrasonicBase float64
	lightBase      float64
	humidityBase   float64

	// Anomaly states for humidity sensor
	isHumidityAnomalous bool
	errorRate           float64
	normalRate          float64

	// Ultrasonic distance progression
	ultrasonicTrend float64
	ultrasonicTime  float64
}

func NewSensorSimulator() *SensorSimulator {
	// MQTT client setup
	opts := mqtt.NewClientOptions()
	opts.AddBroker(MQTT_BROKER)
	opts.SetClientID(fmt.Sprintf("simulator_%d", time.Now().Unix()))
	opts.SetDefaultPublishHandler(func(client mqtt.Client, msg mqtt.Message) {
		fmt.Printf("MQTT: Received unexpected message: %s from topic: %s\n", msg.Payload(), msg.Topic())
	})
	opts.SetConnectionLostHandler(func(client mqtt.Client, err error) {
		fmt.Printf("MQTT: Connection lost: %v\n", err)
	})

	client := mqtt.NewClient(opts)
	if token := client.Connect(); token.Wait() && token.Error() != nil {
		log.Printf("Failed to connect to MQTT broker: %v", token.Error())
	} else {
		log.Println("Connected to MQTT broker")
	}

	return &SensorSimulator{
		mqttClient:          client,
		httpClient:          &http.Client{Timeout: 10 * time.Second},
		startTime:           time.Now(),
		ultrasonicBase:      20.0,  // Base distance 20cm
		lightBase:           500.0, // Base light level 500 lux
		humidityBase:        65.0,  // Base humidity 65%
		isHumidityAnomalous: false,
		errorRate:           0.05, // 5% error rate initially
		normalRate:          0.30, // 30% normal rate when anomalous
		ultrasonicTrend:     0.0,
		ultrasonicTime:      0.0,
	}
}

func (s *SensorSimulator) logEvent(level, category, message, context string) {
	event := LogEvent{
		Timestamp: time.Now(),
		Level:     level,
		Category:  category,
		Message:   message,
		DeviceID:  DEVICE_ID,
		Location:  LOCATION,
		Context:   context,
		FreeHeap:  rand.Intn(50000) + 30000, // Simulate free heap
		Uptime:    int64(time.Since(s.startTime).Seconds()),
	}

	// Send to Loki via HTTP
	s.sendLogToLoki(event)
}

func (s *SensorSimulator) sendLogToLoki(event LogEvent) {
	// Convert timestamp to nanoseconds
	timestampNs := fmt.Sprintf("%d", event.Timestamp.UnixNano())

	// Create log message
	logMessage := fmt.Sprintf("[%s] %s: %s", event.Level, event.Category, event.Message)
	if event.Context != "" {
		logMessage += " | " + event.Context
	}

	// Create Loki payload
	lokiPayload := LokiPayload{
		Streams: []LokiStream{
			{
				Stream: map[string]string{
					"device_id": event.DeviceID,
					"level":     event.Level,
					"category":  event.Category,
					"location":  event.Location,
					"job":       "iot_simulator",
				},
				Values: [][]string{
					{timestampNs, logMessage},
				},
			},
		},
	}

	// Send HTTP request
	jsonData, err := json.Marshal(lokiPayload)
	if err != nil {
		log.Printf("Failed to marshal log payload: %v", err)
		return
	}

	resp, err := s.httpClient.Post(LOKI_URL, "application/json", bytes.NewBuffer(jsonData))
	if err != nil {
		log.Printf("Failed to send log to Loki: %v", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		log.Printf("Loki returned non-204 status: %d", resp.StatusCode)
	} else {
		fmt.Printf("📝 LOG [%s] %s: %s\n", event.Level, event.Category, event.Message)
	}
}

func (s *SensorSimulator) sendMetrics(ultrasonic, light, humidity float64) {
	metrics := MetricsPayload{
		SensorReading: SensorReading{
			Timestamp: time.Now(),
			DeviceID:  DEVICE_ID,
			Location:  LOCATION,
		},
		Ultrasonic: ultrasonic,
		Light:      light,
		Humidity:   humidity,
	}

	jsonData, err := json.Marshal(metrics)
	if err != nil {
		s.logEvent("error", "system", "Failed to marshal metrics", fmt.Sprintf("error=%v", err))
		return
	}

	topic := fmt.Sprintf("%s/%s", METRICS_TOPIC, DEVICE_ID)
	token := s.mqttClient.Publish(topic, 0, false, jsonData)
	token.Wait()

	if token.Error() != nil {
		s.logEvent("error", "network", "Failed to publish metrics", fmt.Sprintf("error=%v", token.Error()))
	} else {
		fmt.Printf("📊 METRICS: Ultrasonic=%.1fcm, Light=%.1flux, Humidity=%.1f%%\n",
			ultrasonic, light, humidity)
	}
}

func (s *SensorSimulator) readUltrasonicSensor() float64 {
	// Simulate distance increasing over time with some noise
	s.ultrasonicTime += 0.1
	s.ultrasonicTrend += 0.05 // Gradual increase

	// Add some random noise
	noise := (rand.Float64() - 0.5) * 2.0

	// Calculate distance with trend and noise
	distance := s.ultrasonicBase + s.ultrasonicTrend + noise

	// Ensure realistic bounds (5cm to 400cm)
	if distance < 5.0 {
		distance = 5.0
	} else if distance > 400.0 {
		distance = 400.0
		s.ultrasonicTrend = 0 // Reset trend when hitting max
		s.logEvent("info", "sensor", "Ultrasonic sensor reached maximum range, resetting trend",
			fmt.Sprintf("max_distance=%.1fcm", distance))
	}

	// Log significant distance changes
	if s.ultrasonicTrend > 0 && int(s.ultrasonicTrend)%10 == 0 && int(s.ultrasonicTrend*10)%10 == 0 {
		s.logEvent("info", "sensor", "Distance trend detected",
			fmt.Sprintf("current_distance=%.1fcm,trend_change=%.1fcm", distance, s.ultrasonicTrend))
	}

	return distance
}

func (s *SensorSimulator) readLightSensor() float64 {
	// Simulate light sensor with daily pattern and random variations
	hour := float64(time.Now().Hour())

	// Daily light pattern (brighter during day)
	dailyPattern := math.Sin((hour - 6) * math.Pi / 12)
	if dailyPattern < 0 {
		dailyPattern = 0
	}

	// Random variations
	variation := (rand.Float64() - 0.5) * 100

	light := s.lightBase + (dailyPattern * 300) + variation

	// Ensure realistic bounds
	if light < 0 {
		light = 0
	} else if light > 1000 {
		light = 1000
	}

	return light
}

func (s *SensorSimulator) readHumiditySensor() float64 {
	var humidity float64
	shouldTriggerEvent := false

	if !s.isHumidityAnomalous {
		// Normal behavior with 5% error rate
		if rand.Float64() < s.errorRate {
			// Generate anomalous value
			humidity = s.generateAnomalousHumidity()
			s.isHumidityAnomalous = true
			shouldTriggerEvent = true
			s.logEvent("warn", "sensor", "Humidity sensor anomaly detected",
				fmt.Sprintf("anomalous_value=%.1f,switching_to_anomalous_mode=true", humidity))
		} else {
			// Generate normal value
			humidity = s.generateNormalHumidity()
		}
	} else {
		// Anomalous behavior with 30% normal rate
		if rand.Float64() < s.normalRate {
			// Generate normal value and switch back
			humidity = s.generateNormalHumidity()
			s.isHumidityAnomalous = false
			shouldTriggerEvent = true
			s.logEvent("info", "sensor", "Humidity sensor recovered to normal",
				fmt.Sprintf("normal_value=%.1f,switching_to_normal_mode=true", humidity))
		} else {
			// Continue generating anomalous values
			humidity = s.generateAnomalousHumidity()
		}
	}

	fmt.Println(shouldTriggerEvent)

	// Log extreme values
	if humidity < 10 || humidity > 95 {
		s.logEvent("warn", "sensor", "Extreme humidity detected",
			fmt.Sprintf("value=%.1f,is_anomalous=%t", humidity, s.isHumidityAnomalous))
	}

	return humidity
}

func (s *SensorSimulator) generateNormalHumidity() float64 {
	// Normal humidity with small variations
	variation := (rand.Float64() - 0.5) * 10 // ±5%
	humidity := s.humidityBase + variation

	// Keep within reasonable bounds for normal operation
	if humidity < 30 {
		humidity = 30
	} else if humidity > 90 {
		humidity = 90
	}

	return humidity
}

func (s *SensorSimulator) generateAnomalousHumidity() float64 {
	// Generate clearly anomalous values
	anomalyType := rand.Intn(3)

	switch anomalyType {
	case 0:
		// Very low humidity
		return rand.Float64() * 15 // 0-15%
	case 1:
		// Very high humidity
		return 95 + rand.Float64()*5 // 95-100%
	default:
		// Impossible values
		return 105 + rand.Float64()*20 // 105-125%
	}
}

func (s *SensorSimulator) simulateSensorFailure() {
	// Randomly simulate sensor failures
	if rand.Float64() < 0.01 { // 1% chance per reading cycle
		failureType := rand.Intn(3)

		switch failureType {
		case 0:
			s.logEvent("error", "sensor", "Ultrasonic sensor timeout",
				"timeout_ms=2000,retries=3,last_good_value="+fmt.Sprintf("%.1f", s.ultrasonicBase))
		case 1:
			s.logEvent("error", "sensor", "Light sensor communication failed",
				"i2c_error=NACK,address=0x23,retries=3")
		case 2:
			s.logEvent("error", "sensor", "Humidity sensor checksum error",
				"expected_checksum=0xAB,received=0xCD,data_corrupted=true")
		}
	}
}

func (s *SensorSimulator) simulateSystemEvents() {
	// Randomly simulate system events
	if rand.Float64() < 0.005 { // 0.5% chance per cycle
		eventType := rand.Intn(4)

		switch eventType {
		case 0:
			s.logEvent("warn", "system", "Memory usage high",
				fmt.Sprintf("free_heap=%d,threshold=25000", 20000+rand.Intn(5000)))
		case 1:
			s.logEvent("info", "network", "WiFi reconnection",
				"ssid=IoT_Network,signal_strength=-"+fmt.Sprintf("%d", 45+rand.Intn(20)))
		case 2:
			s.logEvent("info", "config", "Sensor calibration completed",
				"sensor=humidity,offset_change="+fmt.Sprintf("%.2f", (rand.Float64()-0.5)*2))
		case 3:
			s.logEvent("warn", "network", "MQTT connection unstable",
				"reconnect_count="+fmt.Sprintf("%d", 1+rand.Intn(3))+",last_error=timeout")
		}
	}
}

func (s *SensorSimulator) Run() {
	s.logEvent("info", "system", "Sensor simulator started",
		fmt.Sprintf("version=1.0.0,device_id=%s,location=%s", DEVICE_ID, LOCATION))

	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	readingCount := 0

	for {
		select {
		case <-ticker.C:
			readingCount++

			// Read sensors
			ultrasonic := s.readUltrasonicSensor()
			light := s.readLightSensor()
			humidity := s.readHumiditySensor()

			// Send metrics via MQTT
			s.sendMetrics(ultrasonic, light, humidity)

			// Simulate occasional system events and failures
			s.simulateSystemEvents()
			s.simulateSensorFailure()

			// Log periodic summary
			if readingCount%5 == 0 { // Every minute (30 readings * 2 seconds)
				s.logEvent("info", "system", "Sensor reading summary",
					fmt.Sprintf("readings_completed=%d,uptime_minutes=%.1f,anomaly_mode=%t",
						readingCount, time.Since(s.startTime).Minutes(), s.isHumidityAnomalous))
			}
		}
	}
}

func main() {
	fmt.Println("🚀 Starting IoT Sensor Simulator...")
	fmt.Println("📡 MQTT Broker:", MQTT_BROKER)
	fmt.Println("📊 Loki URL:", LOKI_URL)
	fmt.Println("🏷️  Device ID:", DEVICE_ID)
	fmt.Println("📍 Location:", LOCATION)

	simulator := NewSensorSimulator()
	simulator.logEvent("info", "system", "Sensor simulator starting up",
		fmt.Sprintf("total_uptime=%.1f_seconds", time.Since(simulator.startTime).Seconds()))

	// Graceful shutdown handling could be added here
	defer func() {
		simulator.logEvent("info", "system", "Sensor simulator shutdown",
			fmt.Sprintf("total_uptime=%.1f_minutes", time.Since(simulator.startTime).Minutes()))
		simulator.mqttClient.Disconnect(250)
	}()

	simulator.Run()
}
