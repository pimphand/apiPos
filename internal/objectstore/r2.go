package objectstore

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

const signedPhotoURLTTL = 15 * time.Minute

// R2 stores purchasing evidence in Cloudflare R2.
type R2 struct {
	client    *s3.Client
	presigner *s3.PresignClient
	bucket    string
	publicURL string
}

func NewR2(endpoint, bucket, accessKeyID, secretAccessKey, publicURL string) *R2 {
	credentials := aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
		return aws.Credentials{AccessKeyID: accessKeyID, SecretAccessKey: secretAccessKey, Source: "Cloudflare R2"}, nil
	})
	client := s3.NewFromConfig(aws.Config{Region: "auto", Credentials: credentials}, func(options *s3.Options) {
		options.BaseEndpoint = aws.String(endpoint)
		options.UsePathStyle = true
	})
	return &R2{client: client, presigner: s3.NewPresignClient(client), bucket: bucket, publicURL: strings.TrimRight(publicURL, "/")}
}

func (r *R2) Put(ctx context.Context, key string, data []byte) error {
	return r.PutWithContentType(ctx, key, data, "image/webp")
}

func (r *R2) PutWithContentType(ctx context.Context, key string, data []byte, contentType string) error {
	_, err := r.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(r.bucket),
		Key:           aws.String(key),
		Body:          bytes.NewReader(data),
		ContentLength: aws.Int64(int64(len(data))),
		ContentType:   aws.String(contentType),
		CacheControl:  aws.String("private, no-store"),
	})
	if err != nil {
		return fmt.Errorf("store purchasing attachment: %w", err)
	}
	return nil
}

func (r *R2) Delete(ctx context.Context, key string) error {
	_, err := r.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(r.bucket), Key: aws.String(key)})
	if err != nil {
		return fmt.Errorf("delete purchasing attachment: %w", err)
	}
	return nil
}

func (r *R2) URL(ctx context.Context, key string) (string, error) {
	if r.publicURL != "" {
		return r.publicURL + "/" + key, nil
	}
	request, err := r.presigner.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket:                     aws.String(r.bucket),
		Key:                        aws.String(key),
		ResponseCacheControl:       aws.String("private, no-store"),
		ResponseContentDisposition: aws.String("inline"),
		ResponseContentType:        aws.String("image/webp"),
	}, func(options *s3.PresignOptions) {
		options.Expires = signedPhotoURLTTL
	})
	if err != nil {
		return "", fmt.Errorf("create purchasing attachment URL: %w", err)
	}
	return request.URL, nil
}

// PublicURL returns a stable URL only when a public bucket URL is configured.
func (r *R2) PublicURL(key string) (string, bool) {
	if r.publicURL == "" {
		return "", false
	}
	return r.publicURL + "/" + key, true
}

// PrivateURL always returns a signed URL, even when a public asset URL is configured.
func (r *R2) PrivateURL(ctx context.Context, key, contentType string) (string, error) {
	request, err := r.presigner.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket:                     aws.String(r.bucket),
		Key:                        aws.String(key),
		ResponseCacheControl:       aws.String("private, no-store"),
		ResponseContentDisposition: aws.String("attachment"),
		ResponseContentType:        aws.String(contentType),
	}, func(options *s3.PresignOptions) { options.Expires = signedPhotoURLTTL })
	if err != nil {
		return "", fmt.Errorf("create private document URL: %w", err)
	}
	return request.URL, nil
}
