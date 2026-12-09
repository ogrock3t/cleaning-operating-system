package worker_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	outboxrepo "github.com/ogrock3t/cleaning-operating-system/internal/repository/outbox"
	jobs "github.com/ogrock3t/cleaning-operating-system/internal/worker"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

type publicationFailure struct{ failed chan struct{} }

func (w publicationFailure) Write(p []byte) (int, error) {
	if strings.Contains(string(p), "outbox publish failed") {
		select {
		case w.failed <- struct{}{}:
		default:
		}
	}
	return len(p), nil
}
func kafkaControl(t *testing.T, containerID, action string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	args := []string{action}
	if action == "stop" {
		args = append(args, "--time", "2")
	}
	args = append(args, containerID)
	if output, e := exec.CommandContext(ctx, "docker", args...).CombinedOutput(); e != nil {
		t.Fatalf("test Kafka %s: %v: %s", action, e, output)
	}
}
func TestKafkaOutageRecoveryAndReplay(t *testing.T) {
	brokers := os.Getenv("CLEANOPS_TEST_KAFKA_BROKERS")
	containerID := os.Getenv("CLEANOPS_TEST_KAFKA_CONTAINER")
	if brokers == "" || containerID == "" || os.Getenv("CLEANOPS_TEST_ALLOW_KAFKA_RESTART") != "true" {
		t.Skip("run make test-integration to test broker outage recovery")
	}
	// Only the dedicated test compose project may be stopped by this test.
	inspectCtx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	output, e := exec.CommandContext(inspectCtx, "docker", "inspect", "--format", `{{ index .Config.Labels "com.docker.compose.project" }}`, containerID).CombinedOutput()
	cancel()
	if e != nil || strings.TrimSpace(string(output)) != "cleanops-integration" {
		t.Fatalf("refusing to control a non-test Kafka container: %v", e)
	}
	f := pushes(t)
	f.subscribe(t, f.campus.a)
	topic := "cleanops-recovery-" + strings.ReplaceAll(uuid.NewString(), "-", "")
	producer, e := kgo.NewClient(kgo.SeedBrokers(strings.Split(brokers, ",")...), kgo.RecordDeliveryTimeout(1500*time.Millisecond), kgo.ProduceRequestTimeout(time.Second))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(producer.Close)
	create := kmsg.NewPtrCreateTopicsRequest()
	create.Topics = append(create.Topics, kmsg.CreateTopicsRequestTopic{Topic: topic, NumPartitions: 1, ReplicationFactor: 1})
	createCtx, createCancel := context.WithTimeout(t.Context(), 15*time.Second)
	response, e := producer.Request(createCtx, create)
	createCancel()
	if e != nil {
		t.Fatal(e)
	}
	for _, r := range response.(*kmsg.CreateTopicsResponse).Topics {
		if r.ErrorCode != 0 {
			t.Fatalf("create test topic: code %d", r.ErrorCode)
		}
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		request := kmsg.NewPtrDeleteTopicsRequest()
		request.TopicNames = []string{topic}
		request.Topics = []kmsg.DeleteTopicsRequestTopic{{Topic: &topic}}
		_, _ = producer.Request(ctx, request)
	})
	newConsumer := func(group string) *kgo.Client {
		t.Helper()
		client, e := kgo.NewClient(kgo.SeedBrokers(strings.Split(brokers, ",")...), kgo.ConsumerGroup(group), kgo.ConsumeTopics(topic), kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()), kgo.DisableAutoCommit(), kgo.BlockRebalanceOnPoll())
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(client.Close)
		return client
	}
	loggerOutput := publicationFailure{make(chan struct{}, 1)}
	logger := slog.New(slog.NewTextHandler(loggerOutput, nil))
	firstConsumer := newConsumer("cleanops-integration-" + uuid.NewString())
	pipeline := jobs.New(f.tx, outboxrepo.New(f.tx), producer, firstConsumer, f.workers, nil, logger, f.service)
	// Register recovery before stopping so a failed assertion still restores the test broker.
	t.Cleanup(func() { kafkaControl(t, containerID, "start") })
	t.Log("stopping isolated Kafka broker")
	kafkaControl(t, containerID, "stop")
	// The public report transaction must succeed with Kafka unavailable.
	reportCtx, reportCancel := context.WithTimeout(t.Context(), 5*time.Second)
	receipt, e := f.reports.Execute(reportCtx, f.campus.token, uuid.New(), nil, "created during Kafka outage")
	reportCancel()
	if e != nil {
		t.Fatalf("report failed while Kafka was down: %v", e)
	}
	var taskID uuid.UUID
	if e = f.db.QueryRow(t.Context(), "SELECT task_id FROM reports WHERE id=$1", receipt.Receipt.ID).Scan(&taskID); e != nil {
		t.Fatal(e)
	}
	event, raw := f.event(t, taskID)
	if _, e = f.db.Exec(t.Context(), "UPDATE outbox_events SET topic=$1 WHERE event_id=$2", topic, event.ID); e != nil {
		t.Fatal(e)
	}
	loop(t, pipeline.Relay)
	stopConsumer := loop(t, pipeline.Consume)
	select {
	case <-loggerOutput.failed:
	case <-time.After(15 * time.Second):
		t.Fatal("publisher never observed Kafka outage")
	}
	if count(t, f.db, "SELECT count(*) FROM outbox_events WHERE event_id=$1 AND published_at IS NULL", event.ID) != 1 {
		t.Fatal("failed publication was incorrectly marked published")
	}
	if count(t, f.db, "SELECT count(*) FROM push_deliveries") != 0 {
		t.Fatal("push was queued before event reached Kafka")
	}
	t.Log("report saved in PostgreSQL and outbox retained; restarting Kafka")
	kafkaControl(t, containerID, "start")
	eventually(t, 70*time.Second, "outbox publication and push fanout after broker restart", func() (bool, error) {
		var ready bool
		e := f.db.QueryRow(t.Context(), `SELECT EXISTS(SELECT 1 FROM outbox_events WHERE event_id=$1 AND published_at IS NOT NULL)
  AND EXISTS(SELECT 1 FROM push_deliveries WHERE event_id=$1)`, event.ID).Scan(&ready)
		return ready, e
	})
	barrier := func(client *kgo.Client) uuid.UUID {
		t.Helper()
		b := model.Event{SchemaVersion: 1, ID: uuid.New(), EntityID: uuid.New(), EntityType: "task", Type: "task.created", EntityVersion: 1, OccurredAt: time.Now(), Data: map[string]any{}}
		encoded, e := json.Marshal(b)
		if e != nil {
			t.Fatal(e)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		if e = client.ProduceSync(ctx, &kgo.Record{Topic: topic, Key: []byte(event.EntityID.String()), Value: raw}, &kgo.Record{Topic: topic, Key: []byte(b.EntityID.String()), Value: encoded}).FirstErr(); e != nil {
			t.Fatal(e)
		}
		eventually(t, 20*time.Second, "consumer reached replay barrier", func() (bool, error) {
			return count(t, f.db, "SELECT count(*) FROM processed_events WHERE consumer_name='cleanops-push-v1' AND event_id=$1", b.ID) == 1, nil
		})
		if n := count(t, f.db, "SELECT count(*) FROM push_deliveries WHERE event_id=$1", event.ID); n != 1 {
			t.Fatalf("replay created %d deliveries", n)
		}
		return b.ID
	}
	barrier(producer)
	// Start a replacement consumer from the beginning of the same real topic.
	stopConsumer()
	replacement := newConsumer("cleanops-integration-replay-" + uuid.NewString())
	replayJobs := jobs.New(f.tx, outboxrepo.New(f.tx), producer, replacement, f.workers, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), f.service)
	loop(t, replayJobs.Consume)
	barrier(producer)
	if n := count(t, f.db, "SELECT count(*) FROM reports WHERE task_id=$1", taskID); n != 1 {
		t.Fatalf("Kafka recovery duplicated the original report: %d", n)
	}
	t.Log(fmt.Sprintf("Kafka recovered, event %s published, replay produced one push delivery", event.ID))
}
