package vector

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	weaviate "github.com/weaviate/weaviate/grpc/generated/protocol/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	"github.com/ls1intum/Pyris/internal/config"
)

const (
	requestTimeout = 30 * time.Second
	writeTimeout   = 90 * time.Second
)

// Client shares a Weaviate connection across ingestion and retrieval.
type Client struct {
	endpoint   string
	apiKey     string
	http       *http.Client
	connection *grpc.ClientConn
	rpc        weaviate.WeaviateClient
	rpcError   error

	ctx    context.Context
	cancel context.CancelFunc

	schemaMu      sync.RWMutex
	schemaSetup   *schemaSetup
	schemaReady   bool
	exactBaseURLs map[string]bool
	namedVectors  map[string]bool
}

func New(settings config.Weaviate, httpClient *http.Client) *Client {
	scheme := "http"
	if settings.HTTPSecure {
		scheme = "https"
	}
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	ctx, cancel := context.WithCancel(context.Background())
	created := &Client{
		endpoint:      (&url.URL{Scheme: scheme, Host: net.JoinHostPort(settings.Host, strconv.Itoa(settings.Port))}).String(),
		apiKey:        settings.APIKey,
		http:          httpClient,
		ctx:           ctx,
		cancel:        cancel,
		exactBaseURLs: make(map[string]bool),
		namedVectors:  make(map[string]bool),
	}
	transport := insecure.NewCredentials()
	if settings.GRPCSecure {
		transport = credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS12})
	}
	// Match Weaviate's server default, including responses projecting more than
	// gRPC's 4 MiB client default in census queries.
	const grpcMessageLimit = 100*1024*1024 + 400
	created.connection, created.rpcError = grpc.NewClient(
		"dns:///"+net.JoinHostPort(settings.Host, strconv.Itoa(settings.GRPCPort)),
		grpc.WithTransportCredentials(transport),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(grpcMessageLimit)),
	)
	if created.rpcError == nil {
		created.rpc = weaviate.NewWeaviateClient(created.connection)
	}
	return created
}

func (c *Client) Close() error {
	c.cancel()
	if c.connection == nil {
		return nil
	}
	return c.connection.Close()
}

func (c *Client) Ready(ctx context.Context) error {
	return c.request(ctx, http.MethodGet, "/v1/.well-known/ready", nil, nil)
}

func (c *Client) rpcContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if c.apiKey != "" {
		ctx = metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+c.apiKey)
	}
	return context.WithTimeout(ctx, requestTimeout)
}

type statusError struct {
	code    int
	message string
}

func (e *statusError) Error() string {
	return fmt.Sprintf("Weaviate HTTP %d: %s", e.code, e.message)
}

func hasStatus(err error, status int) bool {
	var response *statusError
	return errors.As(err, &response) && response.code == status
}

func (c *Client) request(ctx context.Context, method, path string, body, result any) error {
	timeout := requestTimeout
	if method != http.MethodGet && method != http.MethodHead {
		timeout = writeTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var input io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		input = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.endpoint+path, input)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	response, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(response.Body, 512))
		return &statusError{response.StatusCode, string(message)}
	}
	if result == nil {
		_, err := io.Copy(io.Discard, response.Body)
		return err
	}
	decoder := json.NewDecoder(response.Body)
	decoder.UseNumber()
	return decoder.Decode(result)
}
