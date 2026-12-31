package infrastructure

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/vsrecorder/core-apiserver/internal/domain/repository"
	"github.com/vsrecorder/core-apiserver/internal/httpclient"
)

// デッキ画像・結果HTMLの保存先の既定値(本番のオブジェクトストレージ)。
const (
	deckAssetDefaultEndpoint = "https://s3.isk01.sakurastorage.jp"
	deckAssetDefaultBucket   = "vsrecorder"
)

// アップロード時のメタデータ。明示しないとオブジェクトストレージは Content-Type を
// application/octet-stream として保存し、CDNもそのまま配信してしまう。
// またCache-Controlが無いとCDNが付けるs-maxageだけになる。s-maxageは共有キャッシュ用の
// 指定なので、ブラウザは「max-ageが無い」とみなして再訪問のたびに再検証(304往復)を行う。
//
// デッキ画像・結果HTMLはどちらもデッキコード単位で内容が変わらない
// (アップロード済みならスキップするため、同じキーが上書きされることはない)。
// そのため画像はブラウザに長期キャッシュさせる。結果HTMLは配信用途ではないので控えめにする。
const (
	deckImageContentType  = "image/jpeg"
	deckImageCacheControl = "public, max-age=31536000, immutable"

	deckResultHTMLContentType  = "text/html; charset=utf-8"
	deckResultHTMLCacheControl = "public, max-age=86400"
)

// deckResultHTMLURLFormat・deckImageURLFormat は取得元のURL。外部サイトへ実通信せずに
// テストできるよう、httptestサーバへ差し替え可能な変数にしている。
var (
	deckResultHTMLURLFormat = "https://www.pokemon-card.com/deck/result.html/deckID/%s"
	deckImageURLFormat      = "https://www.pokemon-card.com/deck/deckView.php/deckID/%s.png"
)

// deckAssetS3API はDeckAssetが使うS3操作のサブセット。実S3へ接続せずに
// テストできるよう、*s3.Clientをこのインターフェース越しに扱う。
type deckAssetS3API interface {
	HeadObject(ctx context.Context, params *s3.HeadObjectInput, optFns ...func(*s3.Options)) (*s3.HeadObjectOutput, error)
	PutObject(ctx context.Context, params *s3.PutObjectInput, optFns ...func(*s3.Options)) (*s3.PutObjectOutput, error)
}

// DeckAssetStorage はデッキ画像・結果HTMLの保存先。
type DeckAssetStorage struct {
	Endpoint string
	Bucket   string
}

// DeckAssetStorageFromEnv は環境変数 DECK_ASSET_S3_ENDPOINT・DECK_ASSET_S3_BUCKET の保存先を返す。
// godotenv.Load() の後に呼ぶ必要があるため、パッケージ変数ではなく関数にしている。
//
// 開発環境で登録したデッキの画像を、本番の公開ストレージへ書かないための指定。
// 未設定・空なら本番の保存先になる。アップロードに失敗するとデッキの登録ごと中止されるので、
// 本番の .env に行が無くても(compose からは空文字が渡る)これまでどおり動く必要がある。
func DeckAssetStorageFromEnv() DeckAssetStorage {
	storage := DeckAssetStorage{
		Endpoint: deckAssetDefaultEndpoint,
		Bucket:   deckAssetDefaultBucket,
	}

	if v := strings.TrimRight(os.Getenv("DECK_ASSET_S3_ENDPOINT"), "/"); v != "" {
		storage.Endpoint = v
	}

	if v := os.Getenv("DECK_ASSET_S3_BUCKET"); v != "" {
		storage.Bucket = v
	}

	return storage
}

type DeckAsset struct {
	logger      *slog.Logger
	storage     DeckAssetStorage
	newS3Client func(ctx context.Context) (deckAssetS3API, error)
}

func NewDeckAsset(logger *slog.Logger, storage DeckAssetStorage) repository.DeckAssetInterface {
	d := &DeckAsset{logger: logger, storage: storage}
	d.newS3Client = d.defaultS3Client

	return d
}

func (i *DeckAsset) defaultS3Client(ctx context.Context) (deckAssetS3API, error) {
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		logError(ctx, err)
		return nil, err
	}

	return s3.NewFromConfig(cfg, func(options *s3.Options) {
		options.BaseEndpoint = aws.String(i.storage.Endpoint)
	}), nil
}

// isNotFound は指定したキーのオブジェクトが存在するかどうかを返す。
// オブジェクトが存在する場合(=アップロード済み)はfalseを返す。
func isNotFound(ctx context.Context, s3client deckAssetS3API, bucket string, key string) (bool, error) {
	if _, err := s3client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	}); err != nil {
		var notFound *types.NotFound
		if errors.As(err, &notFound) {
			return true, nil
		}

		return false, err
	}

	return false, nil
}

func putObject(
	ctx context.Context,
	s3client deckAssetS3API,
	bucket string,
	key string,
	body []byte,
	contentType string,
	cacheControl string,
) error {
	_, err := s3client.PutObject(ctx, &s3.PutObjectInput{
		ACL:          "public-read",
		Bucket:       aws.String(bucket),
		Key:          aws.String(key),
		Body:         bytes.NewReader(body),
		ContentType:  aws.String(contentType),
		CacheControl: aws.String(cacheControl),
	})

	return err
}

func (i *DeckAsset) UploadDeckResultHTML(
	ctx context.Context,
	deckCode string,
) error {
	s3client, err := i.newS3Client(ctx)
	if err != nil {
		logError(ctx, err)
		return err
	}

	key := fmt.Sprintf("deck-result_html/%s", deckCode)

	// すでにアップロードされている場合はスキップする
	notFound, err := isNotFound(ctx, s3client, i.storage.Bucket, key)
	if err != nil {
		logError(ctx, err)
		return err
	}
	if !notFound {
		return nil
	}

	// デッキコードは文字種を検証済みだが、URLのパスに埋め込む値は必ずエスケープして
	// 万一の混入でもパスが変わらないようにする(検証済みの値では変化しない)。
	requestURL := fmt.Sprintf(deckResultHTMLURLFormat, url.PathEscape(deckCode))

	resp, err := httpclient.Get(requestURL)
	if err != nil {
		i.logger.ErrorContext(
			ctx,
			"failed to fetch deck result HTML page",
			slog.String("deck_code", deckCode),
			slog.String("request_url", requestURL),
			slog.String("error_message", err.Error()),
		)

		return err
	}
	defer resp.Body.Close()

	// 異常なレスポンスのHTMLをS3にアップロードしてしまうと、
	// HeadObjectで存在確認をしているため以降ずっと壊れたページを配信し続けることになる。
	// そのためステータスが200以外のときはアップロードせずにエラーを返す。
	if resp.StatusCode != http.StatusOK {
		i.logger.ErrorContext(
			ctx,
			"deck result HTML page returned non-200 status",
			slog.String("deck_code", deckCode),
			slog.String("request_url", requestURL),
			slog.Int("status_code", resp.StatusCode),
		)

		return fmt.Errorf("deck result html page status: %d", resp.StatusCode)
	}

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		i.logger.ErrorContext(
			ctx,
			"failed to read deck result HTML page body",
			slog.String("deck_code", deckCode),
			slog.String("request_url", requestURL),
			slog.String("error_message", err.Error()),
		)

		return err
	}

	// メンテナンス中・存在しないデッキコード・混雑時など、カード情報を含まないページはアップロードしない
	if err := validateDeckResultHTML(bodyBytes); err != nil {
		i.logger.WarnContext(
			ctx,
			"deck result HTML page is not storable",
			slog.String("deck_code", deckCode),
			slog.String("request_url", requestURL),
			slog.String("error_message", err.Error()),
		)

		return err
	}

	return putObject(ctx, s3client, i.storage.Bucket, key, bodyBytes, deckResultHTMLContentType, deckResultHTMLCacheControl)
}

func (i *DeckAsset) UploadDeckImage(
	ctx context.Context,
	deckCode string,
) error {
	s3client, err := i.newS3Client(ctx)
	if err != nil {
		logError(ctx, err)
		return err
	}

	key := fmt.Sprintf("images/decks/%s.jpg", deckCode)

	// すでにアップロードされている場合はスキップする
	notFound, err := isNotFound(ctx, s3client, i.storage.Bucket, key)
	if err != nil {
		logError(ctx, err)
		return err
	}
	if !notFound {
		return nil
	}

	requestURL := fmt.Sprintf(deckImageURLFormat, url.PathEscape(deckCode))

	resp, err := httpclient.Get(requestURL)
	if err != nil {
		i.logger.ErrorContext(
			ctx,
			"failed to fetch deck image",
			slog.String("deck_code", deckCode),
			slog.String("request_url", requestURL),
			slog.String("error_message", err.Error()),
		)

		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		i.logger.ErrorContext(
			ctx,
			"deck image returned non-200 status",
			slog.String("deck_code", deckCode),
			slog.String("request_url", requestURL),
			slog.Int("status_code", resp.StatusCode),
		)

		return fmt.Errorf("deck image status: %d", resp.StatusCode)
	}

	srcImg, _, err := image.Decode(resp.Body)
	if err != nil {
		i.logger.ErrorContext(
			ctx,
			"failed to decode deck image",
			slog.String("deck_code", deckCode),
			slog.String("request_url", requestURL),
			slog.String("error_message", err.Error()),
		)

		return err
	}

	var w bytes.Buffer
	if err := png.Encode(&w, srcImg); err != nil {
		logError(ctx, err)
		return err
	}

	imageBytes, err := convertPNG2JPG(w.Bytes())
	if err != nil {
		logError(ctx, err)
		return err
	}

	return putObject(ctx, s3client, i.storage.Bucket, key, imageBytes, deckImageContentType, deckImageCacheControl)
}

func convertPNG2JPG(imageBytes []byte) ([]byte, error) {
	contentType := http.DetectContentType(imageBytes)

	switch contentType {
	case "image/png":
		img, err := png.Decode(bytes.NewReader(imageBytes))
		if err != nil {
			return nil, err
		}

		buf := new(bytes.Buffer)
		if err := jpeg.Encode(buf, img, nil); err != nil {
			return nil, err
		}

		return buf.Bytes(), nil
	}

	return nil, fmt.Errorf("unable to convert %#v to jpeg", contentType)
}
