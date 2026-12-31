package infrastructure

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/stretchr/testify/require"

	"github.com/vsrecorder/core-apiserver/internal/domain/apperror"
)

// fakeDeckAssetS3 は実S3の代わりに使うインメモリ実装。
type fakeDeckAssetS3 struct {
	mu      sync.Mutex
	objects map[string][]byte
	// CDNがそのまま配信するため、本文だけでなくContent-Type/Cache-Controlも検証できるようにする
	contentTypes  map[string]string
	cacheControls map[string]string
	// 読み書きに指定されたバケット。保存先の指定が両方の操作に効いているかを見る
	buckets map[string]struct{}
}

func newFakeDeckAssetS3() *fakeDeckAssetS3 {
	return &fakeDeckAssetS3{
		objects:       map[string][]byte{},
		contentTypes:  map[string]string{},
		cacheControls: map[string]string{},
		buckets:       map[string]struct{}{},
	}
}

func (f *fakeDeckAssetS3) HeadObject(ctx context.Context, params *s3.HeadObjectInput, optFns ...func(*s3.Options)) (*s3.HeadObjectOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.buckets[*params.Bucket] = struct{}{}

	if _, ok := f.objects[*params.Key]; !ok {
		return nil, &types.NotFound{}
	}

	return &s3.HeadObjectOutput{}, nil
}

func (f *fakeDeckAssetS3) PutObject(ctx context.Context, params *s3.PutObjectInput, optFns ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.buckets[*params.Bucket] = struct{}{}

	body, err := io.ReadAll(params.Body)
	if err != nil {
		return nil, err
	}
	f.objects[*params.Key] = body
	if params.ContentType != nil {
		f.contentTypes[*params.Key] = *params.ContentType
	}
	if params.CacheControl != nil {
		f.cacheControls[*params.Key] = *params.CacheControl
	}

	return &s3.PutObjectOutput{}, nil
}

// setup4DeckAssetInfrastructure はフェイクS3とhttptestサーバを組み込んだDeckAssetを返す。
func setup4DeckAssetInfrastructure(t *testing.T, handler http.HandlerFunc) (*DeckAsset, *fakeDeckAssetS3) {
	t.Helper()

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	originalHTML := deckResultHTMLURLFormat
	originalImage := deckImageURLFormat
	deckResultHTMLURLFormat = server.URL + "/deck/result.html/deckID/%s"
	deckImageURLFormat = server.URL + "/deck/deckView.php/deckID/%s.png"
	t.Cleanup(func() {
		deckResultHTMLURLFormat = originalHTML
		deckImageURLFormat = originalImage
	})

	fakeS3 := newFakeDeckAssetS3()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := &DeckAsset{
		logger:  logger,
		storage: DeckAssetStorage{Endpoint: "http://127.0.0.1:0", Bucket: testDeckAssetBucket},
		newS3Client: func(ctx context.Context) (deckAssetS3API, error) {
			return fakeS3, nil
		},
	}

	return d, fakeS3
}

// testDeckAssetBucket は既定のバケットと違う名前にして、指定したバケットが使われることを確かめる
const testDeckAssetBucket = "test-bucket"

// newTestPNG は1x1のPNG画像を返す。
func newTestPNG(t *testing.T) []byte {
	t.Helper()

	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})

	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))

	return buf.Bytes()
}

// testDeckResultHTML は正常なデッキ結果ページの見本(判定に使うカード情報の部分だけを残したもの)
const testDeckResultHTML = `<html><script>PCGDECK.searchItemName[42372]='ギラティナVSTAR(S12a 111/172)';</script></html>`

func TestDeckAssetInfrastructure(t *testing.T) {
	deckCode := "5dbFbk-uBwjqP-VVk5Vv"

	t.Run("UploadDeckResultHTML", func(t *testing.T) {
		t.Run("正常系_取得したHTMLをS3へアップロードする", func(t *testing.T) {
			d, fakeS3 := setup4DeckAssetInfrastructure(t, func(w http.ResponseWriter, req *http.Request) {
				require.Equal(t, "/deck/result.html/deckID/"+deckCode, req.URL.Path)
				fmt.Fprint(w, testDeckResultHTML)
			})

			require.NoError(t, d.UploadDeckResultHTML(context.Background(), deckCode))

			key := "deck-result_html/" + deckCode
			require.Equal(t, []byte(testDeckResultHTML), fakeS3.objects[key])
			// メタデータを付けないとCDNがapplication/octet-streamのまま配信してしまう
			require.Equal(t, deckResultHTMLContentType, fakeS3.contentTypes[key])
			require.Equal(t, deckResultHTMLCacheControl, fakeS3.cacheControls[key])
			require.Equal(t, map[string]struct{}{testDeckAssetBucket: {}}, fakeS3.buckets)
		})

		t.Run("正常系_アップロード済みなら取得せずスキップする", func(t *testing.T) {
			d, fakeS3 := setup4DeckAssetInfrastructure(t, func(w http.ResponseWriter, req *http.Request) {
				t.Fatal("アップロード済みの場合は外部サイトへ取得しに行ってはいけない")
			})

			key := "deck-result_html/" + deckCode
			fakeS3.objects[key] = []byte("uploaded")

			require.NoError(t, d.UploadDeckResultHTML(context.Background(), deckCode))
			require.Equal(t, []byte("uploaded"), fakeS3.objects[key])
		})

		t.Run("異常系_メンテナンス中はErrUnderMaintenanceを返しアップロードしない", func(t *testing.T) {
			d, fakeS3 := setup4DeckAssetInfrastructure(t, func(w http.ResponseWriter, req *http.Request) {
				fmt.Fprint(w, "<html>現在メンテナンスをしております</html>")
			})

			err := d.UploadDeckResultHTML(context.Background(), deckCode)

			require.ErrorIs(t, err, apperror.ErrUnderMaintenance)
			require.Empty(t, fakeS3.objects)
		})

		t.Run("異常系_不正なデッキコードはErrDeckCodeInvalidを返しアップロードしない", func(t *testing.T) {
			d, fakeS3 := setup4DeckAssetInfrastructure(t, func(w http.ResponseWriter, req *http.Request) {
				fmt.Fprint(w, "<html>デッキコードが正しくありません</html>")
			})

			err := d.UploadDeckResultHTML(context.Background(), deckCode)

			require.ErrorIs(t, err, apperror.ErrDeckCodeInvalid)
			require.Empty(t, fakeS3.objects)
		})

		t.Run("異常系_今の公式サイトの存在しないデッキコードのページはErrDeckCodeInvalidを返しアップロードしない", func(t *testing.T) {
			d, fakeS3 := setup4DeckAssetInfrastructure(t, func(w http.ResponseWriter, req *http.Request) {
				fmt.Fprint(w, `<html><h2>デッキコードエラー</h2><ul><li>入力されたデッキコード[aaaaaa-aaaaaa-aaaaaa]は見つかりません</li></ul></html>`)
			})

			err := d.UploadDeckResultHTML(context.Background(), deckCode)

			require.ErrorIs(t, err, apperror.ErrDeckCodeInvalid)
			require.Empty(t, fakeS3.objects)
		})

		// 2026-11-25 に保存されてしまった混雑時のページ(HTTP 200 で返る)。
		// 保存すると取り直されず、deckcard-api のデッキ詳細が 500 を返し続ける
		t.Run("異常系_混雑時のページはカード情報が無いのでErrUnderMaintenanceを返しアップロードしない", func(t *testing.T) {
			d, fakeS3 := setup4DeckAssetInfrastructure(t, func(w http.ResponseWriter, req *http.Request) {
				fmt.Fprint(w, `<html><head><title>ただいま、アクセスが集中しております。 | ポケモンカードゲーム公式ホームページ</title></head><body><h1>ERROR</h1></body></html>`)
			})

			err := d.UploadDeckResultHTML(context.Background(), deckCode)

			require.ErrorIs(t, err, apperror.ErrUnderMaintenance)
			require.ErrorContains(t, err, "ただいま、アクセスが集中しております。")
			require.Empty(t, fakeS3.objects)
		})

		t.Run("異常系_200以外のステータスはエラーを返しアップロードしない", func(t *testing.T) {
			d, fakeS3 := setup4DeckAssetInfrastructure(t, func(w http.ResponseWriter, req *http.Request) {
				w.WriteHeader(http.StatusServiceUnavailable)
			})

			err := d.UploadDeckResultHTML(context.Background(), deckCode)

			require.Error(t, err)
			require.Empty(t, fakeS3.objects)
		})
	})

	t.Run("UploadDeckImage", func(t *testing.T) {
		t.Run("正常系_取得した画像をJPEGへ変換してアップロードする", func(t *testing.T) {
			d, fakeS3 := setup4DeckAssetInfrastructure(t, func(w http.ResponseWriter, req *http.Request) {
				require.Equal(t, "/deck/deckView.php/deckID/"+deckCode+".png", req.URL.Path)
				w.Write(newTestPNG(t))
			})

			require.NoError(t, d.UploadDeckImage(context.Background(), deckCode))

			key := "images/decks/" + deckCode + ".jpg"
			uploaded, ok := fakeS3.objects[key]
			require.True(t, ok)
			require.Equal(t, "image/jpeg", http.DetectContentType(uploaded))
			// メタデータを付けないとCDNがapplication/octet-streamのまま配信し、
			// Cache-Controlも無いためブラウザが再訪問のたびに再検証してしまう
			require.Equal(t, deckImageContentType, fakeS3.contentTypes[key])
			require.Equal(t, deckImageCacheControl, fakeS3.cacheControls[key])
			require.Equal(t, map[string]struct{}{testDeckAssetBucket: {}}, fakeS3.buckets)
		})

		t.Run("正常系_アップロード済みなら取得せずスキップする", func(t *testing.T) {
			d, fakeS3 := setup4DeckAssetInfrastructure(t, func(w http.ResponseWriter, req *http.Request) {
				t.Fatal("アップロード済みの場合は外部サイトへ取得しに行ってはいけない")
			})

			key := "images/decks/" + deckCode + ".jpg"
			fakeS3.objects[key] = []byte("uploaded")

			require.NoError(t, d.UploadDeckImage(context.Background(), deckCode))
		})

		t.Run("異常系_画像として解釈できないレスポンスはエラーを返す", func(t *testing.T) {
			d, fakeS3 := setup4DeckAssetInfrastructure(t, func(w http.ResponseWriter, req *http.Request) {
				fmt.Fprint(w, "not an image")
			})

			err := d.UploadDeckImage(context.Background(), deckCode)

			require.Error(t, err)
			require.Empty(t, fakeS3.objects)
		})

		t.Run("異常系_200以外のステータスはエラーを返しアップロードしない", func(t *testing.T) {
			d, fakeS3 := setup4DeckAssetInfrastructure(t, func(w http.ResponseWriter, req *http.Request) {
				w.WriteHeader(http.StatusNotFound)
			})

			err := d.UploadDeckImage(context.Background(), deckCode)

			require.Error(t, err)
			require.Empty(t, fakeS3.objects)
		})
	})
}

func TestDeckAssetStorageFromEnv(t *testing.T) {
	// 既定値は定数を使わず書き下す。取り違えると本番でデッキの登録が止まるため、変えたら落ちるようにする
	production := DeckAssetStorage{Endpoint: "https://s3.isk01.sakurastorage.jp", Bucket: "vsrecorder"}

	for name, tt := range map[string]struct {
		endpoint string
		bucket   string
		expected DeckAssetStorage
	}{
		// compose は .env に行が無いとき空文字を渡す
		"正常系_空なら本番の保存先になる": {"", "", production},
		"正常系_指定した保存先になる": {
			"http://127.0.0.1:8333", "vsrecorder-dev",
			DeckAssetStorage{Endpoint: "http://127.0.0.1:8333", Bucket: "vsrecorder-dev"},
		},
		"正常系_接続先の末尾のスラッシュは除く": {
			"http://127.0.0.1:8333/", "vsrecorder-dev",
			DeckAssetStorage{Endpoint: "http://127.0.0.1:8333", Bucket: "vsrecorder-dev"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("DECK_ASSET_S3_ENDPOINT", tt.endpoint)
			t.Setenv("DECK_ASSET_S3_BUCKET", tt.bucket)

			require.Equal(t, tt.expected, DeckAssetStorageFromEnv())
		})
	}
}

// 実際のS3クライアントが、指定した接続先とバケットへ送ることを確かめる。
// ほかのテストはS3クライアントを差し替えているので、接続先の指定が効いているかは分からない。
func TestDeckAssetUploadsToConfiguredStorage(t *testing.T) {
	deckCode := "5dbFbk-uBwjqP-VVk5Vv"

	d, _ := setup4DeckAssetInfrastructure(t, func(w http.ResponseWriter, req *http.Request) {
		fmt.Fprint(w, testDeckResultHTML)
	})

	var mu sync.Mutex
	var requests []string
	storageServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		requests = append(requests, req.Method+" "+req.URL.Path)

		if req.Method == http.MethodHead {
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(storageServer.Close)

	t.Setenv("AWS_REGION", "jp-north-1")
	t.Setenv("AWS_ACCESS_KEY_ID", "test")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test")

	d.storage = DeckAssetStorage{Endpoint: storageServer.URL, Bucket: testDeckAssetBucket}
	d.newS3Client = d.defaultS3Client

	require.NoError(t, d.UploadDeckResultHTML(context.Background(), deckCode))

	path := "/" + testDeckAssetBucket + "/deck-result_html/" + deckCode
	require.Equal(t, []string{"HEAD " + path, "PUT " + path}, requests)
}

func TestConvertPNG2JPG(t *testing.T) {
	t.Run("正常系_PNGをJPEGへ変換する", func(t *testing.T) {
		ret, err := convertPNG2JPG(newTestPNG(t))

		require.NoError(t, err)
		require.Equal(t, "image/jpeg", http.DetectContentType(ret))
	})

	t.Run("異常系_PNG以外はエラーを返す", func(t *testing.T) {
		_, err := convertPNG2JPG([]byte("not a png"))

		require.Error(t, err)
	})
}
