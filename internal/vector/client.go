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

	"github.com/ls1intum/Pyris/internal/config"
	weaviate "github.com/weaviate/weaviate/grpc/generated/protocol/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

const requestTimeout = 30 * time.Second

// Client shares a Weaviate connection across ingestion and retrieval.
type Client struct {
	endpoint string
	apiKey   string
	http     *http.Client
	conn     *grpc.ClientConn
	rpc      weaviate.WeaviateClient
	rpcErr   error

	ctx    context.Context
	cancel context.CancelFunc

	schemasMu    sync.RWMutex
	schemaSetup  *schemaSetup
	schemaReady  bool
	exact        map[string]bool
	namedDefault map[string]bool
}

func New(cfg config.Weaviate, client *http.Client) *Client {
	scheme := "http"
	if cfg.HTTPSecure {
		scheme = "https"
	}
	if client == nil {
		client = http.DefaultClient
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &Client{
		endpoint:     (&url.URL{Scheme: scheme, Host: net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))}).String(),
		apiKey:       cfg.APIKey,
		http:         client,
		ctx:          ctx,
		cancel:       cancel,
		exact:        make(map[string]bool),
		namedDefault: make(map[string]bool),
	}
	transport := insecure.NewCredentials()
	if cfg.GRPCSecure {
		transport = credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS12})
	}
	// Match Weaviate's server default, including responses projecting more than
	// gRPC's 4 MiB client default in census queries.
	const grpcMessageLimit = 100*1024*1024 + 400
	c.conn, c.rpcErr = grpc.NewClient(
		"dns:///"+net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.GRPCPort)),
		grpc.WithTransportCredentials(transport),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(grpcMessageLimit)),
	)
	if c.rpcErr == nil {
		c.rpc = weaviate.NewWeaviateClient(c.conn)
	}
	return c
}

func (c *Client) Close() error {
	c.cancel()
	if c.conn == nil {
		return nil
	}
	return c.conn.Close()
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

func statusIs(err error, status int) bool {
	var response *statusError
	return errors.As(err, &response) && response.code == status
}

func (c *Client) request(ctx context.Context, method, path string, body, result any) error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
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
		message, _ := io.ReadAll(io.LimitReader(response.Body, 4*1024))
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

func (c *Client) GraphQL(ctx context.Context, query string, out any) error {
	return retry(ctx, func() error {
		var response struct {
			Data   json.RawMessage
			Errors []struct{ Message string }
		}
		if err := c.request(ctx, http.MethodPost, "/v1/graphql", map[string]string{"query": query}, &response); err != nil {
			return err
		}
		if len(response.Errors) > 0 {
			return fmt.Errorf("Weaviate GraphQL: %s", response.Errors[0].Message)
		}
		return json.Unmarshal(response.Data, out)
	})
}
