package enterprise

import (
	"context"
	"net"
	"reflect"

	"google.golang.org/grpc"
	"google.golang.org/grpc/status"
)

// otlpMarshaler is implemented by OTLP ExportRequest types (traces, metrics, logs, profiles).
// They use MarshalProto() ([]byte, error) and do not implement proto.Message.
type otlpMarshaler interface {
	SizeProto() int
	MarshalProto([]byte) int
	UnmarshalProto([]byte) error
}

func (e *Ext) GetGRPCClientOptions(ctx context.Context) ([]grpc.DialOption, error) {
	// Use WithChainUnaryInterceptor so we chain with the collector's headers interceptor
	// instead of replacing it (WithUnaryInterceptor would overwrite and drop auth).
	return []grpc.DialOption{
		grpc.WithContextDialer(getDialErrorReportingDialer(e)),
		grpc.WithChainUnaryInterceptor(
			getDataStatsInterceptor(e),
			getErrorLoggingInterceptor(e),
		),
	}, nil
}

// getDialErrorReportingDialer returns a dialer that reports connection/dial errors to the extension.
// Dial errors (e.g. connection refused, timeout) are not visible to unary interceptors because
// they occur before any RPC is sent.
func getDialErrorReportingDialer(e *Ext) func(context.Context, string) (net.Conn, error) {
	return func(ctx context.Context, addr string) (net.Conn, error) {
		var d net.Dialer
		conn, err := d.DialContext(ctx, "tcp", addr)
		if err != nil {
			e.ReportError("grpc/dial:"+addr, 0, err.Error())
			e.markEndpointAsErr(e.epType)
			return nil, err
		}
		return conn, nil
	}
}

func getDataStatsInterceptor(e *Ext) grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		var size int64
		switch m := req.(type) {
		case otlpMarshaler:
			size = int64(m.SizeProto())
		default:
			e.logger.Error("failed to convert type", "actual type", reflect.TypeOf(req))
		}

		err := invoker(ctx, method, req, reply, cc, opts...)
		if size > 0 && err == nil {
			e.ReportDataTransferred(size)
		}
		return err
	}
}

func getErrorLoggingInterceptor(e *Ext) grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		err := invoker(ctx, method, req, reply, cc, opts...)
		if err != nil {
			if shouldLogError(err) {
				e.ReportError(method, int(status.Code(err)), err.Error())
				e.markEndpointAsErr(e.epType)
			}
		}
		return err
	}
}
