package js

import (
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

// TestRelayoutChanInitialized verifies that RelayoutChan is properly
// initialized when creating a new JS instance. This prevents nil channel
// panics when JS code modifies the DOM and calls markDirty().
func TestRelayoutChanInitialized(t *testing.T) {
	// Create a minimal HTML document
	doc := &html.Node{
		Type: html.DocumentNode,
	}
	body := &html.Node{
		Type: html.ElementNode,
		Data: "body",
	}
	doc.AppendChild(body)

	// Create node tree
	nt := nodes.NewNodeTree(body, style.Map{}, make(map[*html.Node]style.Map), nil)

	// Start JS engine
	js, _, _, err := Start(nil, nt)
	if err != nil {
		t.Fatalf("Start() failed: %v", err)
	}
	defer js.Stop()

	// Verify RelayoutChan is initialized
	if js.RelayoutChan == nil {
		t.Error("RelayoutChan is nil after Start()")
	}

	// Verify we can send on the channel without blocking
	select {
	case js.RelayoutChan <- struct{}{}:
		// Success - channel is initialized and has capacity
	default:
		t.Error("Could not send on RelayoutChan - channel may be unbuffered or nil")
	}

	// Verify we can receive what we just sent
	select {
	case <-js.RelayoutChan:
		// Success
	default:
		t.Error("Could not receive from RelayoutChan")
	}
}

// TestMarkDirtyDoesNotBlock verifies that markDirty() is non-blocking
// even when the channel is full.
func TestMarkDirtyDoesNotBlock(t *testing.T) {
	doc := &html.Node{
		Type: html.DocumentNode,
	}
	body := &html.Node{
		Type: html.ElementNode,
		Data: "body",
	}
	doc.AppendChild(body)

	nt := nodes.NewNodeTree(body, style.Map{}, make(map[*html.Node]style.Map), nil)
	js, _, _, err := Start(nil, nt)
	if err != nil {
		t.Fatalf("Start() failed: %v", err)
	}
	defer js.Stop()

	// Fill the channel
	js.RelayoutChan <- struct{}{}

	// Call markDirty multiple times - should not block
	for i := 0; i < 5; i++ {
		js.markDirty() // Should use non-blocking send
	}

	// Drain the channel - should only have 1 item (buffered channel size is 1)
	count := 0
	for {
		select {
		case <-js.RelayoutChan:
			count++
		default:
			goto done
		}
	}
done:
	if count != 1 {
		t.Errorf("Expected 1 item in channel, got %d", count)
	}
}

// TestJobQueueInitialized verifies other essential channels are initialized.
func TestJobQueueInitialized(t *testing.T) {
	doc := &html.Node{
		Type: html.DocumentNode,
	}
	body := &html.Node{
		Type: html.ElementNode,
		Data: "body",
	}
	doc.AppendChild(body)

	nt := nodes.NewNodeTree(body, style.Map{}, make(map[*html.Node]style.Map), nil)
	js, _, _, err := Start(nil, nt)
	if err != nil {
		t.Fatalf("Start() failed: %v", err)
	}
	defer js.Stop()

	if js.jobQueue == nil {
		t.Error("jobQueue is nil after Start()")
	}

	if js.timers == nil {
		t.Error("timers map is nil after Start()")
	}

	if js.nodeCache == nil {
		t.Error("nodeCache map is nil after Start()")
	}

	if js.listeners == nil {
		t.Error("listeners map is nil after Start()")
	}
}
