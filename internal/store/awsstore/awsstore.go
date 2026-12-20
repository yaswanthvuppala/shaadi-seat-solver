package awsstore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	ddbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"

	"shaadi-seating-solver/internal/domain"
	"shaadi-seating-solver/internal/store"
)

const (
	metaSK             = "META"
	gsiPlansPK         = "PLANS"
	jobTTLDays         = 7
	progressThrottleMs = 450
)

// DynamoAPI is the minimal DynamoDB subset required by Store (enables fast unit tests).
type DynamoAPI interface {
	GetItem(ctx context.Context, params *dynamodb.GetItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error)
	PutItem(ctx context.Context, params *dynamodb.PutItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error)
	DeleteItem(ctx context.Context, params *dynamodb.DeleteItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.DeleteItemOutput, error)
	Query(ctx context.Context, params *dynamodb.QueryInput, optFns ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error)
	TransactWriteItems(ctx context.Context, params *dynamodb.TransactWriteItemsInput, optFns ...func(*dynamodb.Options)) (*dynamodb.TransactWriteItemsOutput, error)
}

// S3API is the minimal S3 subset required by Store (enables fast unit tests).
type S3API interface {
	GetObject(ctx context.Context, params *s3.GetObjectInput, optFns ...func(*s3.Options)) (*s3.GetObjectOutput, error)
	PutObject(ctx context.Context, params *s3.PutObjectInput, optFns ...func(*s3.Options)) (*s3.PutObjectOutput, error)
	DeleteObject(ctx context.Context, params *s3.DeleteObjectInput, optFns ...func(*s3.Options)) (*s3.DeleteObjectOutput, error)
	ListObjectsV2(ctx context.Context, params *s3.ListObjectsV2Input, optFns ...func(*s3.Options)) (*s3.ListObjectsV2Output, error)
}

// Config configures the DynamoDB + S3 repository.
type Config struct {
	PlansTable string
	JobsTable  string
	Bucket     string
}

type planMetaRecord struct {
	PK          string `dynamodbav:"pk"`
	SK          string `dynamodbav:"sk"`
	GSI1PK      string `dynamodbav:"gsi1pk,omitempty"`
	GSI1SK      string `dynamodbav:"gsi1sk,omitempty"`
	PlanID      string `dynamodbav:"planId"`
	Name        string `dynamodbav:"name"`
	Version     int    `dynamodbav:"version"`
	IsDemo      bool   `dynamodbav:"isDemo"`
	GuestCount  int    `dynamodbav:"guestCount"`
	TableCount  int    `dynamodbav:"tableCount"`
	GroupCount  int    `dynamodbav:"groupCount"`
	LastJobID   string `dynamodbav:"lastJobId,omitempty"`
	S3Key       string `dynamodbav:"s3Key"`
	MetricsJSON string `dynamodbav:"metricsJson,omitempty"`
	CreatedAt   string `dynamodbav:"createdAt"`
	UpdatedAt   string `dynamodbav:"updatedAt"`
}

type jobRecord struct {
	JobID       string `dynamodbav:"jobId"`
	PlanID      string `dynamodbav:"planId"`
	CreatedAt   string `dynamodbav:"createdAt"`
	PayloadJSON string `dynamodbav:"payloadJson"`
	ExpiresAt   int64  `dynamodbav:"expiresAt"`
}

// Store persists plan metadata/version indexes/jobs in DynamoDB and full SeatingPlan JSON in S3.
type Store struct {
	ddb         DynamoAPI
	s3          S3API
	plansTable  string
	jobsTable   string
	bucket      string
	progressMu  sync.Mutex
	lastJobSync map[string]time.Time
}

var _ store.Repository = (*Store)(nil)

// New creates a DynamoDB + S3 backed store.Repository.
func New(ddb DynamoAPI, s3Client S3API, cfg Config) (*Store, error) {
	if cfg.PlansTable == "" || cfg.JobsTable == "" || cfg.Bucket == "" {
		return nil, errors.New("awsstore requires PlansTable, JobsTable, and Bucket")
	}
	return &Store{
		ddb:         ddb,
		s3:          s3Client,
		plansTable:  cfg.PlansTable,
		jobsTable:   cfg.JobsTable,
		bucket:      cfg.Bucket,
		lastJobSync: make(map[string]time.Time),
	}, nil
}

func (s *Store) CreatePlan(ctx context.Context, plan domain.SeatingPlan) error {
	// Fast pre-check so duplicate CreatePlan calls never overwrite an existing S3 snapshot.
	if _, err := s.getMeta(ctx, plan.ID); err == nil {
		return domain.ErrAlreadyExists
	} else if !errors.Is(err, domain.ErrNotFound) {
		return err
	}

	key := planSnapshotKey(plan.ID, plan.Version)
	metaRec, err := buildMetaRecord(plan, key, true)
	if err != nil {
		return err
	}
	verRec, err := buildVersionRecord(plan, key)
	if err != nil {
		return err
	}
	metaAV, err := attributevalue.MarshalMap(metaRec)
	if err != nil {
		return err
	}
	verAV, err := attributevalue.MarshalMap(verRec)
	if err != nil {
		return err
	}

	// Reserve the S3 key atomically with IfNoneMatch="*" so concurrent duplicates can never clobber it.
	if err := s.putSnapshotConditional(ctx, key, plan); err != nil {
		if errors.Is(err, domain.ErrAlreadyExists) {
			return domain.ErrAlreadyExists
		}
		return err
	}

	_, err = s.ddb.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
		TransactItems: []ddbtypes.TransactWriteItem{
			{
				Put: &ddbtypes.Put{
					TableName:           aws.String(s.plansTable),
					Item:                metaAV,
					ConditionExpression: aws.String("attribute_not_exists(pk)"),
				},
			},
			{
				Put: &ddbtypes.Put{
					TableName: aws.String(s.plansTable),
					Item:      verAV,
				},
			},
		},
	})
	if err != nil {
		_, _ = s.s3.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
		var txErr *ddbtypes.TransactionCanceledException
		if errors.As(err, &txErr) {
			return domain.ErrAlreadyExists
		}
		return fmt.Errorf("create plan in dynamodb: %w", err)
	}
	return nil
}

func (s *Store) GetPlan(ctx context.Context, planID string) (domain.SeatingPlan, error) {
	meta, err := s.getMeta(ctx, planID)
	if err != nil {
		return domain.SeatingPlan{}, err
	}
	return s.getSnapshot(ctx, meta.S3Key)
}

func (s *Store) DeletePlan(ctx context.Context, planID string) error {
	if _, err := s.getMeta(ctx, planID); err != nil {
		return err
	}

	// 1. Delete all DynamoDB items under PLAN#<id> (META + V#*).
	out, err := s.ddb.Query(ctx, &dynamodb.QueryInput{
		TableName:              aws.String(s.plansTable),
		KeyConditionExpression: aws.String("pk = :pk"),
		ExpressionAttributeValues: map[string]ddbtypes.AttributeValue{
			":pk": &ddbtypes.AttributeValueMemberS{Value: planPK(planID)},
		},
	})
	if err != nil {
		return fmt.Errorf("query plan items for delete: %w", err)
	}
	for _, item := range out.Items {
		pk, okPK := item["pk"]
		sk, okSK := item["sk"]
		if !okPK || !okSK {
			continue
		}
		if _, err := s.ddb.DeleteItem(ctx, &dynamodb.DeleteItemInput{
			TableName: aws.String(s.plansTable),
			Key:       map[string]ddbtypes.AttributeValue{"pk": pk, "sk": sk},
		}); err != nil {
			return fmt.Errorf("delete plan item: %w", err)
		}
	}

	// 2. Delete S3 snapshots under plans/{planId}/v/.
	prefix := fmt.Sprintf("plans/%s/v/", planID)
	listOut, err := s.s3.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket: aws.String(s.bucket),
		Prefix: aws.String(prefix),
	})
	if err != nil {
		return fmt.Errorf("list s3 snapshots for delete: %w", err)
	}
	for _, obj := range listOut.Contents {
		if obj.Key == nil {
			continue
		}
		if _, err := s.s3.DeleteObject(ctx, &s3.DeleteObjectInput{
			Bucket: aws.String(s.bucket),
			Key:    obj.Key,
		}); err != nil {
			return fmt.Errorf("delete s3 snapshot %s: %w", *obj.Key, err)
		}
	}

	// 3. Delete jobs linked via byPlanId GSI.
	jobOut, err := s.ddb.Query(ctx, &dynamodb.QueryInput{
		TableName:              aws.String(s.jobsTable),
		IndexName:              aws.String("byPlanId"),
		KeyConditionExpression: aws.String("planId = :pid"),
		ExpressionAttributeValues: map[string]ddbtypes.AttributeValue{
			":pid": &ddbtypes.AttributeValueMemberS{Value: planID},
		},
	})
	if err == nil {
		for _, item := range jobOut.Items {
			jid, ok := item["jobId"]
			if !ok {
				continue
			}
			_, _ = s.ddb.DeleteItem(ctx, &dynamodb.DeleteItemInput{
				TableName: aws.String(s.jobsTable),
				Key:       map[string]ddbtypes.AttributeValue{"jobId": jid},
			})
		}
	}
	return nil
}

func (s *Store) ListPlans(ctx context.Context) ([]domain.PlanSummary, error) {
	out, err := s.ddb.Query(ctx, &dynamodb.QueryInput{
		TableName:              aws.String(s.plansTable),
		IndexName:              aws.String("GSI1"),
		KeyConditionExpression: aws.String("gsi1pk = :pk"),
		ExpressionAttributeValues: map[string]ddbtypes.AttributeValue{
			":pk": &ddbtypes.AttributeValueMemberS{Value: gsiPlansPK},
		},
		ScanIndexForward: aws.Bool(false),
	})
	if err != nil {
		return nil, fmt.Errorf("list plans from GSI1: %w", err)
	}
	summaries := make([]domain.PlanSummary, 0, len(out.Items))
	for _, item := range out.Items {
		var rec planMetaRecord
		if err := attributevalue.UnmarshalMap(item, &rec); err != nil {
			return nil, err
		}
		summaries = append(summaries, rec.toSummary())
	}
	sort.Slice(summaries, func(i, j int) bool {
		return summaries[i].UpdatedAt.After(summaries[j].UpdatedAt)
	})
	return summaries, nil
}

func (s *Store) GetPlanVersion(ctx context.Context, planID string, version int) (domain.SeatingPlan, error) {
	out, err := s.ddb.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(s.plansTable),
		Key: map[string]ddbtypes.AttributeValue{
			"pk": &ddbtypes.AttributeValueMemberS{Value: planPK(planID)},
			"sk": &ddbtypes.AttributeValueMemberS{Value: versionSK(version)},
		},
	})
	if err != nil {
		return domain.SeatingPlan{}, fmt.Errorf("get plan version metadata: %w", err)
	}
	if len(out.Item) == 0 {
		return domain.SeatingPlan{}, domain.ErrNotFound
	}
	var rec planMetaRecord
	if err := attributevalue.UnmarshalMap(out.Item, &rec); err != nil {
		return domain.SeatingPlan{}, err
	}
	return s.getSnapshot(ctx, rec.S3Key)
}

func (s *Store) ListPlanVersions(ctx context.Context, planID string) ([]domain.PlanSummary, error) {
	if _, err := s.getMeta(ctx, planID); err != nil {
		return nil, err
	}
	out, err := s.ddb.Query(ctx, &dynamodb.QueryInput{
		TableName:              aws.String(s.plansTable),
		KeyConditionExpression: aws.String("pk = :pk AND begins_with(sk, :prefix)"),
		ExpressionAttributeValues: map[string]ddbtypes.AttributeValue{
			":pk":     &ddbtypes.AttributeValueMemberS{Value: planPK(planID)},
			":prefix": &ddbtypes.AttributeValueMemberS{Value: "V#"},
		},
		ScanIndexForward: aws.Bool(false),
	})
	if err != nil {
		return nil, fmt.Errorf("list plan versions: %w", err)
	}
	versions := make([]domain.PlanSummary, 0, len(out.Items))
	for _, item := range out.Items {
		var rec planMetaRecord
		if err := attributevalue.UnmarshalMap(item, &rec); err != nil {
			return nil, err
		}
		versions = append(versions, rec.toSummary())
	}
	return versions, nil
}

func (s *Store) UpdatePlanAtomic(
	ctx context.Context,
	planID string,
	expectedVersion *int,
	mutator func(plan *domain.SeatingPlan) error,
) (domain.SeatingPlan, error) {
	meta, err := s.getMeta(ctx, planID)
	if err != nil {
		return domain.SeatingPlan{}, err
	}
	if expectedVersion != nil && meta.Version != *expectedVersion {
		return domain.SeatingPlan{}, &domain.VersionConflictError{
			PlanID:          planID,
			ExpectedVersion: *expectedVersion,
			CurrentVersion:  meta.Version,
		}
	}

	current, err := s.getSnapshot(ctx, meta.S3Key)
	if err != nil {
		return domain.SeatingPlan{}, err
	}

	working := current.Clone()
	prevVersion := meta.Version
	if err := mutator(&working); err != nil {
		return domain.SeatingPlan{}, err
	}

	newKey := planSnapshotKey(planID, working.Version)
	if err := s.putSnapshot(ctx, newKey, working); err != nil {
		return domain.SeatingPlan{}, err
	}

	metaRec, err := buildMetaRecord(working, newKey, true)
	if err != nil {
		return domain.SeatingPlan{}, err
	}
	verRec, err := buildVersionRecord(working, newKey)
	if err != nil {
		return domain.SeatingPlan{}, err
	}
	metaAV, err := attributevalue.MarshalMap(metaRec)
	if err != nil {
		return domain.SeatingPlan{}, err
	}
	verAV, err := attributevalue.MarshalMap(verRec)
	if err != nil {
		return domain.SeatingPlan{}, err
	}

	_, err = s.ddb.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
		TransactItems: []ddbtypes.TransactWriteItem{
			{
				Put: &ddbtypes.Put{
					TableName:           aws.String(s.plansTable),
					Item:                metaAV,
					ConditionExpression: aws.String("version = :expected"),
					ExpressionAttributeValues: map[string]ddbtypes.AttributeValue{
						":expected": &ddbtypes.AttributeValueMemberN{Value: fmt.Sprintf("%d", prevVersion)},
					},
				},
			},
			{
				Put: &ddbtypes.Put{
					TableName: aws.String(s.plansTable),
					Item:      verAV,
				},
			},
		},
	})
	if err != nil {
		if working.Version != prevVersion {
			_, _ = s.s3.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(newKey)})
		}
		var txErr *ddbtypes.TransactionCanceledException
		if errors.As(err, &txErr) {
			latestMeta, gerr := s.getMeta(ctx, planID)
			curVer := prevVersion
			if gerr == nil {
				curVer = latestMeta.Version
			}
			exp := prevVersion
			if expectedVersion != nil {
				exp = *expectedVersion
			}
			return domain.SeatingPlan{}, &domain.VersionConflictError{
				PlanID:          planID,
				ExpectedVersion: exp,
				CurrentVersion:  curVer,
			}
		}
		return domain.SeatingPlan{}, fmt.Errorf("atomic plan update failed: %w", err)
	}

	return working.Clone(), nil
}

func (s *Store) CreateJob(ctx context.Context, job domain.SolveJob) error {
	rec, err := marshalJobRecord(job)
	if err != nil {
		return err
	}
	av, err := attributevalue.MarshalMap(rec)
	if err != nil {
		return err
	}
	_, err = s.ddb.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:           aws.String(s.jobsTable),
		Item:                av,
		ConditionExpression: aws.String("attribute_not_exists(jobId)"),
	})
	if err != nil {
		var condErr *ddbtypes.ConditionalCheckFailedException
		if errors.As(err, &condErr) {
			return domain.ErrAlreadyExists
		}
		return fmt.Errorf("create job in dynamodb: %w", err)
	}
	return nil
}

func (s *Store) GetJob(ctx context.Context, jobID string) (domain.SolveJob, error) {
	out, err := s.ddb.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(s.jobsTable),
		Key: map[string]ddbtypes.AttributeValue{
			"jobId": &ddbtypes.AttributeValueMemberS{Value: jobID},
		},
	})
	if err != nil {
		return domain.SolveJob{}, fmt.Errorf("get job from dynamodb: %w", err)
	}
	if len(out.Item) == 0 {
		return domain.SolveJob{}, domain.ErrNotFound
	}
	var rec jobRecord
	if err := attributevalue.UnmarshalMap(out.Item, &rec); err != nil {
		return domain.SolveJob{}, err
	}
	var job domain.SolveJob
	if err := json.Unmarshal([]byte(rec.PayloadJSON), &job); err != nil {
		return domain.SolveJob{}, err
	}
	return job, nil
}

func (s *Store) UpdateJob(ctx context.Context, jobID string, mutator func(job *domain.SolveJob) error) (domain.SolveJob, error) {
	job, err := s.GetJob(ctx, jobID)
	if err != nil {
		return domain.SolveJob{}, err
	}
	prevStatus := job.Status
	if err := mutator(&job); err != nil {
		return domain.SolveJob{}, err
	}

	// Throttle intermediate progress ticks when status remains JobRunning.
	if prevStatus == domain.JobRunning && job.Status == domain.JobRunning && job.Progress < 100 {
		s.progressMu.Lock()
		last := s.lastJobSync[jobID]
		if time.Since(last) < progressThrottleMs*time.Millisecond {
			s.progressMu.Unlock()
			return job, nil
		}
		s.lastJobSync[jobID] = time.Now()
		s.progressMu.Unlock()
	} else if job.Status == domain.JobCompleted || job.Status == domain.JobFailed {
		s.progressMu.Lock()
		delete(s.lastJobSync, jobID)
		s.progressMu.Unlock()
	}

	rec, err := marshalJobRecord(job)
	if err != nil {
		return domain.SolveJob{}, err
	}
	av, err := attributevalue.MarshalMap(rec)
	if err != nil {
		return domain.SolveJob{}, err
	}
	if _, err := s.ddb.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(s.jobsTable),
		Item:      av,
	}); err != nil {
		return domain.SolveJob{}, fmt.Errorf("update job in dynamodb: %w", err)
	}
	return job, nil
}

// --- internal helpers ---

func (s *Store) getMeta(ctx context.Context, planID string) (planMetaRecord, error) {
	out, err := s.ddb.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(s.plansTable),
		Key: map[string]ddbtypes.AttributeValue{
			"pk": &ddbtypes.AttributeValueMemberS{Value: planPK(planID)},
			"sk": &ddbtypes.AttributeValueMemberS{Value: metaSK},
		},
	})
	if err != nil {
		return planMetaRecord{}, fmt.Errorf("get plan metadata: %w", err)
	}
	if len(out.Item) == 0 {
		return planMetaRecord{}, domain.ErrNotFound
	}
	var rec planMetaRecord
	if err := attributevalue.UnmarshalMap(out.Item, &rec); err != nil {
		return planMetaRecord{}, err
	}
	return rec, nil
}

func (s *Store) putSnapshot(ctx context.Context, key string, plan domain.SeatingPlan) error {
	raw, err := json.Marshal(plan)
	if err != nil {
		return err
	}
	_, err = s.s3.PutObject(ctx, &s3.PutObjectInput{
		Bucket:               aws.String(s.bucket),
		Key:                  aws.String(key),
		Body:                 bytes.NewReader(raw),
		ContentType:          aws.String("application/json; charset=utf-8"),
		ServerSideEncryption: s3types.ServerSideEncryptionAes256,
	})
	if err != nil {
		return fmt.Errorf("put s3 snapshot %s: %w", key, err)
	}
	return nil
}

func (s *Store) putSnapshotConditional(ctx context.Context, key string, plan domain.SeatingPlan) error {
	raw, err := json.Marshal(plan)
	if err != nil {
		return err
	}
	_, err = s.s3.PutObject(ctx, &s3.PutObjectInput{
		Bucket:               aws.String(s.bucket),
		Key:                  aws.String(key),
		Body:                 bytes.NewReader(raw),
		ContentType:          aws.String("application/json; charset=utf-8"),
		ServerSideEncryption: s3types.ServerSideEncryptionAes256,
		IfNoneMatch:          aws.String("*"),
	})
	if err != nil {
		var apiErr smithy.APIError
		if errors.As(err, &apiErr) && apiErr.ErrorCode() == "PreconditionFailed" {
			return domain.ErrAlreadyExists
		}
		return fmt.Errorf("put s3 snapshot %s: %w", key, err)
	}
	return nil
}

func (s *Store) getSnapshot(ctx context.Context, key string) (domain.SeatingPlan, error) {
	out, err := s.s3.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		var noSuchKey *s3types.NoSuchKey
		if errors.As(err, &noSuchKey) {
			return domain.SeatingPlan{}, domain.ErrNotFound
		}
		return domain.SeatingPlan{}, fmt.Errorf("get s3 snapshot %s: %w", key, err)
	}
	defer out.Body.Close()
	raw, err := io.ReadAll(out.Body)
	if err != nil {
		return domain.SeatingPlan{}, err
	}
	var plan domain.SeatingPlan
	if err := json.Unmarshal(raw, &plan); err != nil {
		return domain.SeatingPlan{}, fmt.Errorf("decode s3 snapshot %s: %w", key, err)
	}
	return plan, nil
}

func buildMetaRecord(plan domain.SeatingPlan, s3Key string, includeGSI bool) (planMetaRecord, error) {
	var metricsJSON string
	if plan.Metrics != nil {
		b, err := json.Marshal(plan.Metrics)
		if err != nil {
			return planMetaRecord{}, err
		}
		metricsJSON = string(b)
	}
	updated := plan.UpdatedAt.UTC().Format(time.RFC3339Nano)
	rec := planMetaRecord{
		PK:          planPK(plan.ID),
		SK:          metaSK,
		PlanID:      plan.ID,
		Name:        plan.Name,
		Version:     plan.Version,
		IsDemo:      plan.IsDemo,
		GuestCount:  len(plan.Guests),
		TableCount:  len(plan.Tables),
		GroupCount:  len(plan.Groups),
		LastJobID:   plan.LastJobID,
		S3Key:       s3Key,
		MetricsJSON: metricsJSON,
		CreatedAt:   plan.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:   updated,
	}
	if includeGSI {
		rec.GSI1PK = gsiPlansPK
		rec.GSI1SK = updated
	}
	return rec, nil
}

func buildVersionRecord(plan domain.SeatingPlan, s3Key string) (planMetaRecord, error) {
	rec, err := buildMetaRecord(plan, s3Key, false)
	if err != nil {
		return planMetaRecord{}, err
	}
	rec.SK = versionSK(plan.Version)
	return rec, nil
}

func (r planMetaRecord) toSummary() domain.PlanSummary {
	var m *domain.SolverMetrics
	if r.MetricsJSON != "" {
		var parsed domain.SolverMetrics
		if err := json.Unmarshal([]byte(r.MetricsJSON), &parsed); err == nil {
			m = &parsed
		}
	}
	created, _ := time.Parse(time.RFC3339Nano, r.CreatedAt)
	updated, _ := time.Parse(time.RFC3339Nano, r.UpdatedAt)
	return domain.PlanSummary{
		ID:         r.PlanID,
		Name:       r.Name,
		Version:    r.Version,
		IsDemo:     r.IsDemo,
		GuestCount: r.GuestCount,
		TableCount: r.TableCount,
		GroupCount: r.GroupCount,
		LastJobID:  r.LastJobID,
		Metrics:    m,
		CreatedAt:  created,
		UpdatedAt:  updated,
	}
}

func marshalJobRecord(job domain.SolveJob) (jobRecord, error) {
	raw, err := json.Marshal(job)
	if err != nil {
		return jobRecord{}, err
	}
	return jobRecord{
		JobID:       job.ID,
		PlanID:      job.PlanID,
		CreatedAt:   job.CreatedAt.UTC().Format(time.RFC3339Nano),
		PayloadJSON: string(raw),
		ExpiresAt:   time.Now().UTC().Add(jobTTLDays * 24 * time.Hour).Unix(),
	}, nil
}

func planPK(planID string) string {
	return "PLAN#" + planID
}

func versionSK(ver int) string {
	return fmt.Sprintf("V#%06d", ver)
}

func planSnapshotKey(planID string, ver int) string {
	return fmt.Sprintf("plans/%s/v/%06d.json", planID, ver)
}
