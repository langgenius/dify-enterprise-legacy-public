package oss

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/bucket"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/object"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/objectcontent"
)

type Object struct {
	Bucket        string
	Key           string
	Content       []byte
	Sha256        string
	Crc32         string
	ContentLength int64
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type ObjectMeta struct {
	ContentLength int64
	Sha256        string
	Crc32         string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// ObjectRepo defines the interface for object storage operations.
// All methods accept a bucket name and resolve it to the underlying bucket entity internally.
type ObjectRepo interface {
	data.TransactionalRepository[ObjectRepo]

	// EnsureBucket creates the bucket if it does not already exist.
	EnsureBucket(ctx context.Context, bucket string) error
	// BucketExists reports whether a bucket with the given name exists.
	BucketExists(ctx context.Context, bucket string) (bool, error)

	// Save stores an object with the given bucket, key, and content.
	// If an object with the same bucket and key exists, it will be overwritten.
	// The bucket must exist before calling Save.
	Save(ctx context.Context, bucket, key string, content []byte) error
	// Load retrieves an object by bucket and key.
	Load(ctx context.Context, bucket, key string) (*Object, error)
	Meta(ctx context.Context, bucket, key string) (*ObjectMeta, error)
	// Delete removes an object by bucket and key.
	Delete(ctx context.Context, bucket, key string) error
	CleanUp(ctx context.Context, bucket string, since time.Time) error
}

type objectRepo struct {
	client *ent.Client
	tx     *ent.Tx
}

// NewObjectRepo creates a new ObjectRepo instance
func NewObjectRepo(client data.EnterpriseClient) ObjectRepo {
	return &objectRepo{
		client: client,
	}
}

// resolveBucketID looks up the bucket ID by name.
func (r *objectRepo) resolveBucketID(ctx context.Context, name string) (uuid.UUID, error) {
	b, err := r.client.Bucket.Query().
		Where(bucket.Name(name)).
		Select(bucket.FieldID).
		First(ctx)
	if err != nil {
		return uuid.UUID{}, err
	}
	return b.ID, nil
}

func (r *objectRepo) EnsureBucket(ctx context.Context, name string) error {
	exists, err := r.client.Bucket.Query().
		Where(bucket.Name(name)).
		Exist(ctx)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	return r.client.Bucket.Create().
		SetName(name).
		Exec(ctx)
}

func (r *objectRepo) BucketExists(ctx context.Context, name string) (bool, error) {
	return r.client.Bucket.Query().
		Where(bucket.Name(name)).
		Exist(ctx)
}

func (r *objectRepo) Save(ctx context.Context, bucketName, key string, content []byte) error {
	bucketID, err := r.resolveBucketID(ctx, bucketName)
	if err != nil {
		return err
	}

	existing, err := r.client.Object.Query().
		Where(object.BucketID(bucketID), object.Key(key)).
		First(ctx)
	if err != nil && !data.IsNotFound(err) {
		return err
	}

	s256 := checksumSha256(content)
	crc32 := checksumCrc32(content)

	if existing != nil {
		_, err = existing.
			Update().
			SetContentLength(int64(len(content))).
			SetSha256(s256).
			SetCrc32(crc32).
			Save(ctx)
		if err != nil {
			return err
		}
		return r.saveContent(ctx, existing, content)
	}

	saved, err := r.client.Object.Create().
		SetBucketID(bucketID).
		SetKey(key).
		SetSha256(s256).
		SetContentLength(int64(len(content))).
		SetCrc32(crc32).
		Save(ctx)
	if err != nil {
		return err
	}

	return r.saveContent(ctx, saved, content)
}

// TODO: implement multi-versioning if required in the future.
func (r *objectRepo) saveContent(ctx context.Context, obj *ent.Object, content []byte) error {
	existing, err := r.client.ObjectContent.Query().
		Where(objectcontent.ID(obj.ContentID)).
		First(ctx)
	if err != nil && !data.IsNotFound(err) {
		return err
	}
	if data.IsNotFound(err) {
		_, err = r.client.ObjectContent.Create().
			SetID(obj.ContentID).
			SetObjectID(obj.ID).
			SetContent(content).
			Save(ctx)
		return err
	}
	_, err = existing.Update().SetContent(content).Save(ctx)
	return err
}

func (r *objectRepo) Load(ctx context.Context, bucketName, key string) (*Object, error) {
	bucketID, err := r.resolveBucketID(ctx, bucketName)
	if err != nil {
		return nil, err
	}

	obj, err := r.client.Object.Query().
		Where(object.BucketID(bucketID), object.Key(key)).
		First(ctx)
	if err != nil {
		return nil, err
	}
	content, err := r.client.ObjectContent.Query().
		Where(objectcontent.ID(obj.ContentID)).
		First(ctx)
	if err != nil {
		return nil, err
	}

	return &Object{
		Bucket:        bucketName,
		Key:           obj.Key,
		Content:       content.Content,
		Sha256:        obj.Sha256,
		ContentLength: obj.ContentLength,
		CreatedAt:     obj.CreatedAt,
		UpdatedAt:     obj.UpdatedAt,
		Crc32:         obj.Crc32,
	}, nil
}

func (r *objectRepo) Delete(ctx context.Context, bucketName, key string) error {
	bucketID, err := r.resolveBucketID(ctx, bucketName)
	if err != nil {
		if data.IsNotFound(err) {
			return nil
		}
		return err
	}

	obj, err := r.client.Object.Query().
		Where(object.BucketID(bucketID), object.Key(key)).
		First(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return nil
		}
		return err
	}
	_, err = r.client.Object.Delete().
		Where(object.BucketID(bucketID), object.Key(key)).
		Exec(ctx)
	if err != nil {
		return err
	}
	_, err = r.client.ObjectContent.Delete().
		Where(objectcontent.ObjectID(obj.ID)).
		Exec(ctx)
	return err
}

func (r *objectRepo) Meta(ctx context.Context, bucketName, key string) (*ObjectMeta, error) {
	bucketID, err := r.resolveBucketID(ctx, bucketName)
	if err != nil {
		return nil, err
	}

	obj, err := r.client.Object.Query().
		Where(object.BucketID(bucketID), object.Key(key)).
		Select(
			object.FieldContentLength,
			object.FieldSha256,
			object.FieldCrc32,
			object.FieldCreatedAt,
			object.FieldUpdatedAt).
		First(ctx)
	if err != nil {
		return nil, err
	}
	return &ObjectMeta{
		ContentLength: obj.ContentLength,
		Sha256:        obj.Sha256,
		Crc32:         obj.Crc32,
		CreatedAt:     obj.CreatedAt,
		UpdatedAt:     obj.UpdatedAt,
	}, nil
}

func (r *objectRepo) CleanUp(ctx context.Context, bucketName string, since time.Time) error {
	bucketID, err := r.resolveBucketID(ctx, bucketName)
	if err != nil {
		if data.IsNotFound(err) {
			return nil
		}
		return err
	}

	metasToDelete, err := r.client.Object.Query().
		Where(object.BucketID(bucketID), object.UpdatedAtLT(since)).
		All(ctx)
	if err != nil {
		return err
	}
	for _, meta := range metasToDelete {
		if err := r.Delete(ctx, bucketName, meta.Key); err != nil {
			return err
		}
	}
	return nil
}

func (r *objectRepo) Begin(ctx context.Context) (data.TransactionalRepository[ObjectRepo], error) {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	return &objectRepo{
		client: tx.Client(),
		tx:     tx,
	}, nil
}

func (r *objectRepo) GetTx() data.Transaction {
	return r.tx
}

func (r *objectRepo) Unwrap() ObjectRepo {
	return r
}
