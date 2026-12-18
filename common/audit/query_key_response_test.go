package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/athena"
)

type auditKeyTestHTTPClient func(*http.Request) (*http.Response, error)

func (f auditKeyTestHTTPClient) Do(req *http.Request) (*http.Response, error) { return f(req) }

func TestQueryDetailRedactsHistoricalGeminiKey(t *testing.T) {
	resetForTest()
	t.Cleanup(resetForTest)
	pkgConfig = loadConfigEnabledForTest()
	pkgConfig.BodyS3Bucket = ""
	pkgConfig.redactSet = map[string]struct{}{"authorization": {}}
	storedHeaders := `{"x-goog-api-key":["synthetic-historical-key"],"Content-Type":["application/json"],"Authorization":["Bearer synthetic-token"]}`
	client := auditKeyTestHTTPClient(func(req *http.Request) (*http.Response, error) {
		var body string
		switch target := req.Header.Get("X-Amz-Target"); {
		case strings.HasSuffix(target, ".StartQueryExecution"):
			body = `{"QueryExecutionId":"synthetic-query"}`
		case strings.HasSuffix(target, ".GetQueryExecution"):
			body = `{"QueryExecution":{"Status":{"State":"SUCCEEDED"}}}`
		case strings.HasSuffix(target, ".GetQueryResults"):
			body = fmt.Sprintf(`{"ResultSet":{"ResultSetMetadata":{"ColumnInfo":[{"Name":"original_req_headers","Type":"varchar"},{"Name":"converted_req_headers","Type":"varchar"}]},"Rows":[{"Data":[{"VarCharValue":"original_req_headers"},{"VarCharValue":"converted_req_headers"}]},{"Data":[{"VarCharValue":%q},{"VarCharValue":%q}]}]}}`, storedHeaders, storedHeaders)
		default:
			return nil, fmt.Errorf("未预期的 Athena 操作: %s", target)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/x-amz-json-1.1"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	awsClient = &awsAuditClient{
		cfg: pkgConfig,
		ath: athena.NewFromConfig(aws.Config{
			Region: "us-east-1", Credentials: credentials.NewStaticCredentialsProvider("synthetic", "synthetic", ""), HTTPClient: client,
		}),
	}
	detail, err := QueryDetail(context.Background(), "synthetic-request", 1, 2)
	if err != nil || detail == nil {
		t.Fatalf("查询模拟历史记录失败: %v", err)
	}
	response, err := json.Marshal(detail)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"synthetic-historical-key", "synthetic-token"} {
		if strings.Contains(string(response), key) {
			t.Fatal("历史审计详情响应仍含明文凭据")
		}
	}
	for _, raw := range []string{detail.OriginalReqHeaders, detail.ConvertedReqHeaders} {
		var headers http.Header
		if err := json.Unmarshal([]byte(raw), &headers); err != nil {
			t.Fatal(err)
		}
		if headers["x-goog-api-key"][0] != redactedValue || headers.Get("Content-Type") != "application/json" {
			t.Fatal("应脱敏 Gemini key 并保留普通请求头")
		}
	}
}
