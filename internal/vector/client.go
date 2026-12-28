package vector

// This file contains the connection and the HTTP requests.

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

// Time limits of a single request.
const (
	// requestTimeout applies to reading and to all gRPC calls.
	requestTimeout = 30 * time.Second
	// writeTimeout applies to HTTP requests that change something. They take
	// longer while Weaviate updates its index.
	writeTimeout = 90 * time.Second
)

// Client is the connection to Weaviate. All methods can be used by many
// goroutines.
type Client struct {
	endpoint   string
	apiKey     string
	http       *http.Client
	connection *grpc.ClientConn
	rpc        weaviate.WeaviateClient
	// rpcError is the reason why the gRPC connection could not be prepared.
	// Searches return it. The HTTP part works anyway.
	rpcError error

	// ctx ends with [Client.Close]. It belongs to the background work of the
	// client, not to a request.
	ctx    context.Context
	cancel context.CancelFunc

	// schemaMu protects the fields below.
	schemaMu sync.RWMutex
	// schemaSetup is the running call of [Client.EnsureSchema], or nil.
	schemaSetup *schemaSetup
	// schemaReady is true once all collections exist.
	schemaReady bool
	// exactBaseURLs says for each collection whether [Client.HasExactBaseURLs]
	// is true.
	exactBaseURLs map[string]bool
	// namedVectors says for each collection whether its vector has the name
	// "default". The first collections of Pyris have a vector without a name,
	// and Weaviate cannot change that.
	namedVectors map[string]bool
}

// New prepares a client without connecting. A database that is not running yet
// is therefore no error. If httpClient is nil, the default client is used. Call
// [Client.Close] at the end.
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

// Close ends the background work and closes the gRPC connection.
func (c *Client) Close() error {
	c.cancel()
	if c.connection == nil {
		return nil
	}
	return c.connection.Close()
}

// Ready returns nil if the database can handle requests.
func (c *Client) Ready(ctx context.Context) error {
	return c.request(ctx, http.MethodGet, "/v1/.well-known/ready", nil, nil)
}

// rpcContext adds the key and the time limit for one gRPC call.
func (c *Client) rpcContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if c.apiKey != "" {
		ctx = metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+c.apiKey)
	}
	return context.WithTimeout(ctx, requestTimeout)
}

// statusError is a response with an HTTP status that is no success.
type statusError struct {
	code int
	// message is the beginning of the response.
	message string
}

// Error returns the status and the message.
func (e *statusError) Error() string {
	return fmt.Sprintf("Weaviate HTTP %d: %s", e.code, e.message)
}

// hasStatus reports whether err is a response with this HTTP status.
func hasStatus(err error, status int) bool {
	var response *statusError
	return errors.As(err, &response) && response.code == status
}

// request sends one HTTP request without repetition. body is encoded as JSON
// unless it is nil, and the reply is decoded into result unless that is nil.
// Numbers in values of the type any stay exact, because IDs of Artemis can be
// larger than a float64 can hold.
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
