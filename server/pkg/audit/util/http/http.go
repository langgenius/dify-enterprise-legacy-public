package http

import "net/url"

type HTTPMethod string

// HTTP methods constants
// These constants represent the standard HTTP methods used in web applications.
// They can be used to define the type of HTTP request being made, such as GET, POST, PUT, DELETE, etc.
const (
	HTTP_METHOD_GET     HTTPMethod = "GET"
	HTTP_METHOD_POST    HTTPMethod = "POST"
	HTTP_METHOD_PUT     HTTPMethod = "PUT"
	HTTP_METHOD_DELETE  HTTPMethod = "DELETE"
	HTTP_METHOD_PATCH   HTTPMethod = "PATCH"
	HTTP_METHOD_OPTIONS HTTPMethod = "OPTIONS"
	HTTP_METHOD_HEAD    HTTPMethod = "HEAD"
	HTTP_METHOD_TRACE   HTTPMethod = "TRACE"
)

func (m HTTPMethod) String() string {
	return string(m)
}

func ConvertStringToHTTPMethod(method string) HTTPMethod {
	switch method {
	case "GET":
		return HTTP_METHOD_GET
	case "POST":
		return HTTP_METHOD_POST
	case "PUT":
		return HTTP_METHOD_PUT
	case "DELETE":
		return HTTP_METHOD_DELETE
	case "PATCH":
		return HTTP_METHOD_PATCH
	case "OPTIONS":
		return HTTP_METHOD_OPTIONS
	case "HEAD":
		return HTTP_METHOD_HEAD
	case "TRACE":
		return HTTP_METHOD_TRACE
	default:
		return HTTP_METHOD_GET
	}
}

func ParseQueryParams(query string) map[string][]string {
	params := make(map[string][]string)
	if query == "" {
		return params
	}
	// parse query params
	queryParams, _ := url.ParseQuery(query)
	for k, v := range queryParams {
		if len(v) > 0 {
			params[k] = v
		}
	}
	return params
}
