package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// KeyValue is the two commands the Redis store needs, and nothing else.
// Narrow on purpose: the surface that could behave differently in production
// is small enough to read.
type KeyValue interface {
	// Get reports a key that is not there as found == false.
	Get(ctx context.Context, key string) (value string, found bool, err error)
	Set(ctx context.Context, key, value string, ttl time.Duration) error
}

// Namespaced, because a Redis is rarely one application's alone.
func redisKey(sessionID string) string { return "auto-learn:session:" + sessionID }

// Redis keeps sessions in Redis, which is what lets there be more than one
// API process.
//
// /propose writes the proposal here, including the tier-2 wordings the client
// is deliberately not sent, and /card reads it back to release one. With the
// store in process memory those two calls had to land in the same instance.
type Redis struct {
	kv  KeyValue
	now func() time.Time
}

// NewRedis makes a store over a connection.
func NewRedis(kv KeyValue) *Redis {
	return &Redis{kv: kv, now: time.Now}
}

func (s *Redis) Create(ctx context.Context, option string, sentences []Sentence) (*Proposal, error) {
	proposal := build(option, sentences, s.now())
	encoded, err := json.Marshal(proposal)
	if err != nil {
		return nil, fmt.Errorf("encoding a session: %w", err)
	}
	// Expiry is Redis's job, not a sweeper of ours: the same hour the memory
	// store gives a session, enforced by the thing that holds it.
	if err := s.kv.Set(ctx, redisKey(proposal.ID), string(encoded), TTL); err != nil {
		return nil, fmt.Errorf("storing a session: %w", err)
	}
	return proposal, nil
}

func (s *Redis) Get(ctx context.Context, id string) (*Proposal, bool, error) {
	stored, found, err := s.kv.Get(ctx, redisKey(id))
	if err != nil {
		return nil, false, fmt.Errorf("reading a session: %w", err)
	}
	if !found {
		return nil, false, nil
	}

	var proposal Proposal
	if json.Unmarshal([]byte(stored), &proposal) != nil {
		// Written by a version that shaped sessions differently, or
		// truncated. An expired session is already a case the client handles,
		// and that is the honest answer here instead of a 500 about JSON.
		return nil, false, nil
	}
	return &proposal, true, nil
}

// Connect opens the connection a deployed store uses.
func Connect(url string) (KeyValue, error) {
	options, err := redis.ParseURL(url)
	if err != nil {
		return nil, fmt.Errorf("REDIS_URL is not a Redis URL: %w", err)
	}
	// A session lookup that hangs is worse than one that fails: the reader is
	// holding an open card waiting for a wording, and "that session has
	// expired" is at least an answer they can act on.
	options.DialTimeout = 3 * time.Second
	options.ReadTimeout = 3 * time.Second
	options.WriteTimeout = 3 * time.Second
	options.MaxRetries = 2
	return redisClient{redis.NewClient(options)}, nil
}

type redisClient struct{ client *redis.Client }

func (c redisClient) Get(ctx context.Context, key string) (string, bool, error) {
	value, err := c.client.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	return value, err == nil, err
}

func (c redisClient) Set(ctx context.Context, key, value string, ttl time.Duration) error {
	return c.client.Set(ctx, key, value, ttl).Err()
}
