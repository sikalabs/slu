package server

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"math/rand"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/sikalabs/slu/version"

	"gopkg.in/yaml.v3"
)

var promInfo = prometheus.NewGauge(prometheus.GaugeOpts{
	Name: "example_info",
	Help: "Instance info",
	ConstLabels: prometheus.Labels{
		"version": version.Version,
		"cmd0":    "slu",
		"cmd1":    "metrics-generator",
	},
})

var promRequestDurationSeconds = prometheus.NewHistogramVec(
	prometheus.HistogramOpts{
		Namespace: "example",
		Name:      "request_duration_seconds",
		Help:      "Request duration in seconds",
		Buckets:   []float64{.01, .05, .1, .2, .5, 1, 2, 5},
	},
	[]string{"status_code", "path", "method"},
)

var promResponseSizeBytes = prometheus.NewSummaryVec(
	prometheus.SummaryOpts{
		Namespace:  "example",
		Name:       "response_size_bytes",
		Help:       "Response size in bytes",
		Objectives: map[float64]float64{0.5: 0.05, 0.9: 0.01, 0.99: 0.001},
	},
	[]string{"status_code", "path", "method"},
)

var promQueueLength = prometheus.NewGauge(prometheus.GaugeOpts{
	Namespace: "example",
	Name:      "queue_length",
	Help:      "Number of items in the queue (random walk)",
})

var promTemperatureCelsius = prometheus.NewGauge(prometheus.GaugeOpts{
	Namespace: "example",
	Name:      "temperature_celsius",
	Help:      "Temperature in degrees Celsius (sine wave with noise)",
})

var promDiskSizeBytes = prometheus.NewGauge(prometheus.GaugeOpts{
	Namespace: "example",
	Name:      "disk_size_bytes",
	Help:      "Disk size in bytes",
})

var promDiskUsageBytes = prometheus.NewGauge(prometheus.GaugeOpts{
	Namespace: "example",
	Name:      "disk_usage_bytes",
	Help:      "Disk usage in bytes (grows until full, then resets)",
})

type ServerStateMetrics struct {
	StatusCode            int     `yaml:"StatusCode"`
	Path                  string  `yaml:"Path"`
	Method                string  `yaml:"Method"`
	Duration              float64 `yaml:"Duration"`
	DurationDeviationPerc int     `yaml:"DurationDeviationPerc"`
	Rate                  int     `yaml:"Rate"`
	RateDeviationPerc     int     `yaml:"RateDeviationPerc"`
	// ResponseSize in bytes, defaults to defaultResponseSize if not set
	ResponseSize              float64 `yaml:"ResponseSize"`
	ResponseSizeDeviationPerc int     `yaml:"ResponseSizeDeviationPerc"`
}

type ServerState struct {
	Metrics []ServerStateMetrics `yaml:"Metrics"`
}

type ServerConfig struct {
	Metrics []ServerStateMetrics `yaml:"Metrics"`
}

var State ServerState

const defaultResponseSize = 1024
const defaultResponseSizeDeviationPerc = 50

func getSleepTime(rate int) time.Duration {
	return time.Duration(time.Duration(1000./float64(rate)) * time.Millisecond)
}

func addDeviationPerc(n float64, d int) float64 {
	if d == 0 {
		return n
	}
	r := float64(-d/2+rand.Intn(d)) / 100.
	return n + n*r
}

func runMetrics() {
	window := 60
	for {
		for _, metric := range State.Metrics {
			go func(m ServerStateMetrics) {
				responseSize := m.ResponseSize
				responseSizeDeviationPerc := m.ResponseSizeDeviationPerc
				if responseSize == 0 {
					responseSize = defaultResponseSize
					responseSizeDeviationPerc = defaultResponseSizeDeviationPerc
				}
				rate := int(addDeviationPerc(float64(window*m.Rate), m.RateDeviationPerc))
				for i := 0; i < rate; i++ {
					promRequestDurationSeconds.WithLabelValues(
						strconv.Itoa(m.StatusCode),
						m.Path,
						m.Method,
					).Observe(addDeviationPerc(m.Duration, m.DurationDeviationPerc))
					promResponseSizeBytes.WithLabelValues(
						strconv.Itoa(m.StatusCode),
						m.Path,
						m.Method,
					).Observe(addDeviationPerc(responseSize, responseSizeDeviationPerc))
					time.Sleep(getSleepTime(m.Rate))
				}
			}(metric)
		}
		time.Sleep(time.Duration(window) * time.Second)
	}
}

// runQueueLength simulates a queue length as a random walk between 0 and 100
func runQueueLength() {
	queueLength := 20
	for {
		queueLength += rand.Intn(11) - 5
		if queueLength < 0 {
			queueLength = 0
		}
		if queueLength > 100 {
			queueLength = 100
		}
		promQueueLength.Set(float64(queueLength))
		time.Sleep(time.Second)
	}
}

// runTemperatureCelsius simulates a temperature oscillating around 22 °C
// with an amplitude of 3 °C, a period of 10 minutes and a small noise
func runTemperatureCelsius() {
	start := time.Now()
	period := 10 * time.Minute
	for {
		phase := 2 * math.Pi * time.Since(start).Seconds() / period.Seconds()
		noise := rand.Float64()*0.6 - 0.3
		promTemperatureCelsius.Set(22 + 3*math.Sin(phase) + noise)
		time.Sleep(time.Second)
	}
}

// runDiskUsage simulates a disk which fills up from 40 % to 100 % in about
// 2 hours, then it is cleaned up back to 40 % and starts filling again
func runDiskUsage() {
	diskSize := float64(100 << 30) // 100 GiB
	resetUsage := diskSize * 0.4
	fillDuration := 2 * time.Hour
	avgGrowthPerSecond := (diskSize - resetUsage) / fillDuration.Seconds()

	promDiskSizeBytes.Set(diskSize)
	diskUsage := resetUsage
	for {
		// random growth between 0 and 2x the average
		diskUsage += avgGrowthPerSecond * rand.Float64() * 2
		if diskUsage >= diskSize {
			diskUsage = resetUsage
		}
		promDiskUsageBytes.Set(diskUsage)
		time.Sleep(time.Second)
	}
}

func Server(addr string, config ServerConfig) {
	prometheus.MustRegister(promRequestDurationSeconds)
	prometheus.MustRegister(promResponseSizeBytes)
	prometheus.MustRegister(promQueueLength)
	prometheus.MustRegister(promTemperatureCelsius)
	prometheus.MustRegister(promDiskSizeBytes)
	prometheus.MustRegister(promDiskUsageBytes)
	prometheus.MustRegister(promInfo)
	promInfo.Set(1)

	http.Handle("/metrics", promhttp.Handler())

	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]string{
			"_version": version.Version,
			"cmd0":     "slu",
			"cmd1":     "metrics-generator",
			"metrics":  "/metrics",
		})
	})

	State = ServerState{
		Metrics: config.Metrics,
	}

	go runMetrics()
	go runQueueLength()
	go runTemperatureCelsius()
	go runDiskUsage()

	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("[slu " + version.Version + "] Server started on 0.0.0.0:" + port + ", see http://127.0.0.1:" + port)
	log.Fatal(http.ListenAndServe(addr, nil))
}

func ServerWithConfig(addr, configPath string) {
	var config ServerConfig
	var err error
	f, err := os.ReadFile(configPath)
	if err != nil {
		log.Fatal(err)
	}
	err = yaml.Unmarshal(f, &config)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(config)
	Server(addr, config)
}

func ServerWithDefaultConfig(addr string) {
	config := ServerConfig{
		Metrics: []ServerStateMetrics{
			{
				StatusCode:                200,
				Path:                      "/foo",
				Method:                    "GET",
				Duration:                  0.3,
				DurationDeviationPerc:     10,
				Rate:                      10,
				RateDeviationPerc:         20,
				ResponseSize:              2048,
				ResponseSizeDeviationPerc: 50,
			},
			{
				StatusCode:                200,
				Path:                      "/bar",
				Method:                    "GET",
				Duration:                  0.1,
				DurationDeviationPerc:     10,
				Rate:                      20,
				RateDeviationPerc:         40,
				ResponseSize:              512,
				ResponseSizeDeviationPerc: 50,
			},
			{
				StatusCode:                200,
				Path:                      "/baz",
				Method:                    "GET",
				Duration:                  0.7,
				DurationDeviationPerc:     10,
				Rate:                      11,
				RateDeviationPerc:         10,
				ResponseSize:              16384,
				ResponseSizeDeviationPerc: 80,
			},
			{
				StatusCode:                502,
				Path:                      "/baz",
				Method:                    "GET",
				Duration:                  0.01,
				DurationDeviationPerc:     10,
				Rate:                      1,
				RateDeviationPerc:         10,
				ResponseSize:              150,
				ResponseSizeDeviationPerc: 10,
			},
		},
	}
	Server(addr, config)
}
