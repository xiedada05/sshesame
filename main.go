package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path"
	"strconv"
	"syscall"

	"github.com/adrg/xdg"
	"github.com/jaksi/sshutils"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var (
	infoLogger    *log.Logger
	warningLogger *log.Logger
	errorLogger   *log.Logger
)

func init() {
	infoLogger = log.New(os.Stderr, "INFO ", log.LstdFlags)
	warningLogger = log.New(os.Stderr, "WARNING ", log.LstdFlags)
	errorLogger = log.New(os.Stderr, "ERROR ", log.LstdFlags)
}

func flagOrEnv(flagValue string, envName string) string {
	if flagValue != "" {
		return flagValue
	}
	return os.Getenv(envName)
}

// flagOrEnvBool resolves the JSON logging setting: an explicitly passed
// -json flag wins, then SSHESAME_JSON, otherwise nil ("not set").
func flagOrEnvBool(flagSet bool, envName string) *bool {
	if flagSet {
		enabled := true
		return &enabled
	}
	if value := os.Getenv(envName); value != "" {
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			errorLogger.Fatalf("Invalid value for %s: %q", envName, value)
		}
		return &parsed
	}
	return nil
}

func main() {
	configFile := flag.String("config", "", "optional config file")
	dataDir := flag.String("data_dir", path.Join(xdg.DataHome, "sshesame"), "data directory to store automatically generated host keys in")
	listenAddress := flag.String("listen", "", "listen address (overrides config; env SSHESAME_LISTEN)")
	mongoDBConnString := flag.String("mongodb_uri", "", "MongoDB connection string (overrides config; env SSHESAME_MONGODB_URI)")
	mongoDBDatabase := flag.String("mongodb_database", "", "MongoDB database (overrides config; env SSHESAME_MONGODB_DATABASE)")
	mongoDBCollection := flag.String("mongodb_collection", "", "MongoDB collection (overrides config; env SSHESAME_MONGODB_COLLECTION)")
	jsonLogging := flag.Bool("json", false, "output activity logs as JSON (overrides config; env SSHESAME_JSON)")
	flag.Parse()

	jsonOverride := flagOrEnvBool(*jsonLogging, "SSHESAME_JSON")
	overrides := configOverrides{
		listenAddress:     flagOrEnv(*listenAddress, "SSHESAME_LISTEN"),
		mongoDBConnString: flagOrEnv(*mongoDBConnString, "SSHESAME_MONGODB_URI"),
		mongoDBDatabase:   flagOrEnv(*mongoDBDatabase, "SSHESAME_MONGODB_DATABASE"),
		mongoDBCollection: flagOrEnv(*mongoDBCollection, "SSHESAME_MONGODB_COLLECTION"),
		jsonLogging:       jsonOverride,
	}

	cfg := &config{}
	configString := ""
	if *configFile != "" {
		configBytes, err := os.ReadFile(*configFile)
		if err != nil {
			errorLogger.Fatalf("Failed to read config file: %v", err)
		}
		configString = string(configBytes)
	}
	err := cfg.loadWithOverrides(configString, *dataDir, overrides)
	if err != nil {
		errorLogger.Fatalf("Failed to load config: %v", err)
	}
	reloadSignals := make(chan os.Signal, 1)
	defer close(reloadSignals)
	go func() {
		for signal := range reloadSignals {
			infoLogger.Printf("Reloading config due to %s", signal)
			configBytes, err := os.ReadFile(*configFile)
			if err != nil {
				warningLogger.Printf("Failed to read config file: %v", err)
			}
			configString = string(configBytes)
			err = cfg.loadWithOverrides(configString, *dataDir, overrides)
			if err != nil {
				warningLogger.Printf("Failed to reload config: %v", err)
			}
		}
	}()
	signal.Notify(reloadSignals, syscall.SIGHUP)

	listener, err := sshutils.Listen(cfg.Server.ListenAddress, cfg.sshConfig)
	if err != nil {
		errorLogger.Fatalf("Failed to listen for connections: %v", err)
	}
	defer listener.Close()

	shutdownSignals := make(chan os.Signal, 1)
	shutdown := make(chan struct{})
	go func() {
		signal, ok := <-shutdownSignals
		if !ok {
			return
		}
		infoLogger.Printf("Shutting down due to %s", signal)
		listener.Close()
		close(shutdown)
	}()
	signal.Notify(shutdownSignals, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(shutdownSignals)
	defer close(shutdownSignals)

	infoLogger.Printf("Listening on %v", listener.Addr())

	if cfg.Logging.MetricsAddress != "" {
		http.Handle("/metrics", promhttp.Handler())
		infoLogger.Printf("Serving metrics on %v", cfg.Logging.MetricsAddress)
		go func() {
			if err := http.ListenAndServe(cfg.Logging.MetricsAddress, nil); err != nil {
				errorLogger.Fatalf("Failed to serve metrics: %v", err)
			}
		}()
	}

	for {
		conn, err := listener.Accept()
		if err != nil {
			select {
			case <-shutdown:
				// Listener was closed due to shutdown; exit the accept loop.
			default:
				warningLogger.Printf("Failed to accept connection: %v", err)
				continue
			}
			break
		}
		go handleConnection(conn, cfg)
	}

	if cfg.mongoDBHandle != nil {
		cfg.mongoDBHandle.close()
	}
}
