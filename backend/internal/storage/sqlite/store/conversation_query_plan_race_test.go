//go:build race

package store_test

import "time"

// conversationSnapshotBudget is how long the long-conversation read may take.
// Under -race it took 2.6s on the development machine, and 0.14s without -race
// (1.7s without the turn indexes).
const conversationSnapshotBudget = 15 * time.Second
