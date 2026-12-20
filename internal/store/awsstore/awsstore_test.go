package awsstore

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	ddbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"

	"shaadi-seating-solver/internal/domain"
)

type fakeDDB struct {
	mu     sync.Mutex
	tables map[string]map[string]map[string]ddbtypes.AttributeValue
}

func newFakeDDB() *fakeDDB {
	return &fakeDDB{tables: make(map[string]map[string]map[string]ddbtypes.AttributeValue)}
}

func itemKey(item map[string]ddbtypes.AttributeValue) string {
	if jid, ok := item["jobId"].(*ddbtypes.AttributeValueMemberS); ok {
		return jid.Value
	}
	pk := item["pk"].(*ddbtypes.AttributeValueMemberS).Value
	sk := item["sk"].(*ddbtypes.AttributeValueMemberS).Value
	return pk + "|" + sk
}

func (f *fakeDDB) ensure(tbl string) map[string]map[string]ddbtypes.AttributeValue {
	if f.tables[tbl] == nil {
		f.tables[tbl] = make(map[string]map[string]ddbtypes.AttributeValue)
	}
	return f.tables[tbl]
}

func (f *fakeDDB) GetItem(_ context.Context, in *dynamodb.GetItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	tbl := f.ensure(*in.TableName)
	return &dynamodb.GetItemOutput{Item: tbl[itemKey(in.Key)]}, nil
}

func (f *fakeDDB) PutItem(_ context.Context, in *dynamodb.PutItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	tbl := f.ensure(*in.TableName)
	k := itemKey(in.Item)
	if in.ConditionExpression != nil && strings.Contains(*in.ConditionExpression, "attribute_not_exists") {
		if _, exists := tbl[k]; exists {
			return nil, &ddbtypes.ConditionalCheckFailedException{}
		}
	}
	tbl[k] = in.Item
	return &dynamodb.PutItemOutput{}, nil
}

func (f *fakeDDB) DeleteItem(_ context.Context, in *dynamodb.DeleteItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.DeleteItemOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.ensure(*in.TableName), itemKey(in.Key))
	return &dynamodb.DeleteItemOutput{}, nil
}

func (f *fakeDDB) Query(_ context.Context, in *dynamodb.QueryInput, _ ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	tbl := f.ensure(*in.TableName)
	var items []map[string]ddbtypes.AttributeValue
	if in.IndexName != nil && *in.IndexName == "GSI1" {
		want := in.ExpressionAttributeValues[":pk"].(*ddbtypes.AttributeValueMemberS).Value
		for _, it := range tbl {
			if g, ok := it["gsi1pk"].(*ddbtypes.AttributeValueMemberS); ok && g.Value == want {
				items = append(items, it)
			}
		}
	} else if in.IndexName != nil && *in.IndexName == "byPlanId" {
		want := in.ExpressionAttributeValues[":pid"].(*ddbtypes.AttributeValueMemberS).Value
		for _, it := range tbl {
			if p, ok := it["planId"].(*ddbtypes.AttributeValueMemberS); ok && p.Value == want {
				items = append(items, it)
			}
		}
	} else {
		wantPK := in.ExpressionAttributeValues[":pk"].(*ddbtypes.AttributeValueMemberS).Value
		prefix := ""
		if p, ok := in.ExpressionAttributeValues[":prefix"].(*ddbtypes.AttributeValueMemberS); ok {
			prefix = p.Value
		}
		for _, it := range tbl {
			pk := it["pk"].(*ddbtypes.AttributeValueMemberS).Value
			sk := it["sk"].(*ddbtypes.AttributeValueMemberS).Value
			if pk == wantPK && (prefix == "" || strings.HasPrefix(sk, prefix)) {
				items = append(items, it)
			}
		}
		sort.Slice(items, func(i, j int) bool {
			a := items[i]["sk"].(*ddbtypes.AttributeValueMemberS).Value
			b := items[j]["sk"].(*ddbtypes.AttributeValueMemberS).Value
			if in.ScanIndexForward != nil && !*in.ScanIndexForward {
				return a > b
			}
			return a < b
		})
	}
	return &dynamodb.QueryOutput{Items: items}, nil
}

func (f *fakeDDB) TransactWriteItems(_ context.Context, in *dynamodb.TransactWriteItemsInput, _ ...func(*dynamodb.Options)) (*dynamodb.TransactWriteItemsOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	// Check conditions before writing any item (atomic simulation).
	for _, ti := range in.TransactItems {
		if ti.Put == nil || ti.Put.ConditionExpression == nil {
			continue
		}
		tbl := f.ensure(*ti.Put.TableName)
		k := itemKey(ti.Put.Item)
		cond := *ti.Put.ConditionExpression
		if strings.Contains(cond, "attribute_not_exists(pk)") {
			if _, exists := tbl[k]; exists {
				return nil, &ddbtypes.TransactionCanceledException{}
			}
		}
		if strings.Contains(cond, "version = :expected") {
			existing, ok := tbl[k]
			if !ok {
				return nil, &ddbtypes.TransactionCanceledException{}
			}
			gotVer := existing["version"].(*ddbtypes.AttributeValueMemberN).Value
			wantVer := ti.Put.ExpressionAttributeValues[":expected"].(*ddbtypes.AttributeValueMemberN).Value
			if gotVer != wantVer {
				return nil, &ddbtypes.TransactionCanceledException{}
			}
		}
	}
	for _, ti := range in.TransactItems {
		if ti.Put != nil {
			f.ensure(*ti.Put.TableName)[itemKey(ti.Put.Item)] = ti.Put.Item
		}
	}
	return &dynamodb.TransactWriteItemsOutput{}, nil
}

type fakeS3 struct {
	mu      sync.Mutex
	objects map[string][]byte
}

func newFakeS3() *fakeS3 {
	return &fakeS3{objects: make(map[string][]byte)}
}

func (f *fakeS3) PutObject(_ context.Context, in *s3.PutObjectInput, _ ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	data, _ := io.ReadAll(in.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	if in.IfNoneMatch != nil && *in.IfNoneMatch == "*" {
		if _, exists := f.objects[*in.Key]; exists {
			return nil, &smithy.GenericAPIError{Code: "PreconditionFailed", Message: "key already exists"}
		}
	}
	f.objects[*in.Key] = data
	return &s3.PutObjectOutput{}, nil
}

func (f *fakeS3) GetObject(_ context.Context, in *s3.GetObjectInput, _ ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	data, ok := f.objects[*in.Key]
	if !ok {
		return nil, &s3types.NoSuchKey{}
	}
	return &s3.GetObjectOutput{Body: io.NopCloser(bytes.NewReader(data))}, nil
}

func (f *fakeS3) DeleteObject(_ context.Context, in *s3.DeleteObjectInput, _ ...func(*s3.Options)) (*s3.DeleteObjectOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.objects, *in.Key)
	return &s3.DeleteObjectOutput{}, nil
}

func (f *fakeS3) ListObjectsV2(_ context.Context, in *s3.ListObjectsV2Input, _ ...func(*s3.Options)) (*s3.ListObjectsV2Output, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var contents []s3types.Object
	for k := range f.objects {
		if strings.HasPrefix(k, *in.Prefix) {
			contents = append(contents, s3types.Object{Key: aws.String(k)})
		}
	}
	return &s3.ListObjectsV2Output{Contents: contents}, nil
}

func TestAWSStoreLifecycleOptimisticLockAndDelete(t *testing.T) {
	ctx := context.Background()
	ddb := newFakeDDB()
	s3c := newFakeS3()
	st, err := New(ddb, s3c, Config{
		PlansTable: "shaadi-plans",
		JobsTable:  "shaadi-jobs",
		Bucket:     "shaadi-bucket",
	})
	if err != nil {
		t.Fatalf("New store: %v", err)
	}

	now := time.Now().UTC()
	plan := domain.SeatingPlan{
		ID:      "p1",
		Name:    "Meera & Kabir Reception",
		Version: 1,
		Guests:  []domain.Guest{{ID: "g1", Name: "Ramesh Kulkarni", RequiresWheelchair: true}},
		Tables:  []domain.Table{{ID: "t1", Label: "Table A", Capacity: 6, Zone: domain.ZoneWarm, WheelchairAccessible: true}},
		CreatedAt: now,
		UpdatedAt: now,
	}

	if err := st.CreatePlan(ctx, plan); err != nil {
		t.Fatalf("CreatePlan: %v", err)
	}
	// Duplicate plan must fail with ErrAlreadyExists and leave original intact.
	if err := st.CreatePlan(ctx, plan); !errors.Is(err, domain.ErrAlreadyExists) {
		t.Fatalf("expected ErrAlreadyExists, got %v", err)
	}

	got, err := st.GetPlan(ctx, "p1")
	if err != nil || len(got.Guests) != 1 || got.Guests[0].Name != "Ramesh Kulkarni" {
		t.Fatalf("GetPlan mismatch: got=%+v err=%v", got, err)
	}

	// Optimistic version mismatch must fail.
	stale := 99
	if _, err := st.UpdatePlanAtomic(ctx, "p1", &stale, func(p *domain.SeatingPlan) error {
		p.Name = "Should Not Apply"
		return nil
	}); !errors.Is(err, domain.ErrVersionConflict) {
		t.Fatalf("expected ErrVersionConflict, got %v", err)
	}

	// Valid atomic update bumps version and persists snapshot v2 in S3.
	exp := 1
	updated, err := st.UpdatePlanAtomic(ctx, "p1", &exp, func(p *domain.SeatingPlan) error {
		p.Guests = append(p.Guests, domain.Guest{ID: "g2", Name: "Suresh Kulkarni"})
		p.Version++
		p.UpdatedAt = now.Add(time.Minute)
		return nil
	})
	if err != nil || updated.Version != 2 || len(updated.Guests) != 2 {
		t.Fatalf("UpdatePlanAtomic failed: updated=%+v err=%v", updated, err)
	}

	// Version history returns v2 and v1.
	versions, err := st.ListPlanVersions(ctx, "p1")
	if err != nil || len(versions) != 2 || versions[0].Version != 2 {
		t.Fatalf("ListPlanVersions unexpected: %+v err=%v", versions, err)
	}
	v1, err := st.GetPlanVersion(ctx, "p1", 1)
	if err != nil || len(v1.Guests) != 1 {
		t.Fatalf("GetPlanVersion(1) unexpected: %+v err=%v", v1, err)
	}

	// Jobs lifecycle persists and cleans up on DeletePlan.
	job := domain.SolveJob{ID: "j1", PlanID: "p1", Status: domain.JobQueued, CreatedAt: now}
	if err := st.CreateJob(ctx, job); err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	if _, err := st.UpdateJob(ctx, "j1", func(j *domain.SolveJob) error {
		j.Status = domain.JobCompleted
		j.Progress = 100
		return nil
	}); err != nil {
		t.Fatalf("UpdateJob: %v", err)
	}
	gotJob, err := st.GetJob(ctx, "j1")
	if err != nil || gotJob.Status != domain.JobCompleted {
		t.Fatalf("GetJob unexpected: %+v err=%v", gotJob, err)
	}

	// ListPlans via GSI1 returns our plan.
	list, err := st.ListPlans(ctx)
	if err != nil || len(list) != 1 || list[0].ID != "p1" {
		t.Fatalf("ListPlans unexpected: %+v err=%v", list, err)
	}

	// DeletePlan removes DynamoDB metadata, version items, S3 snapshots, and jobs.
	if err := st.DeletePlan(ctx, "p1"); err != nil {
		t.Fatalf("DeletePlan: %v", err)
	}
	if _, err := st.GetPlan(ctx, "p1"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
	if _, err := st.GetJob(ctx, "j1"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected job deleted after DeletePlan, got %v", err)
	}
	if len(s3c.objects) != 0 {
		t.Fatalf("expected all S3 objects removed, left %d", len(s3c.objects))
	}
}
