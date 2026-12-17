package AppStoreConnect

import (
	"context"
	"fmt"
	"io"
)

// ReportsService provides access to the sales and finance report
// endpoints on App Store Connect.
//
// Apple serves these reports as gzipped TSV files, keyed by a set of
// mandatory filter parameters (vendorNumber, reportType, frequency,
// reportDate, ...). Callers are responsible for supplying the correct
// combination of filters for the report they want.
//
// See https://developer.apple.com/documentation/appstoreconnectapi/download_sales_and_trends_reports
// and https://developer.apple.com/documentation/appstoreconnectapi/download_finance_reports
type ReportsService struct {
	svc *Service
}

// SalesReportRequest describes a request for Apple's sales and trends
// report download endpoint.
//
// VendorNumber, ReportType, ReportSubType, and Frequency are required by
// Apple; ReportDate and Version are optional (for example, certain snapshot
// or latest-period queries omit ReportDate).
//
// Reference for valid values:
// https://developer.apple.com/help/app-store-connect/reference/report-types
type SalesReportRequest struct {
	VendorNumber  string // required, e.g. "85000001"
	ReportType    string // required, e.g. "SALES", "SUBSCRIBER", "PRE_ORDER"
	ReportSubType string // required, e.g. "SUMMARY", "DETAILED"
	Frequency     string // required, e.g. "DAILY", "WEEKLY", "MONTHLY", "YEARLY"
	ReportDate    string // optional, e.g. "2025-03-01" (format depends on Frequency)
	Version       string // optional, e.g. "1_0"
}

// FinanceReportRequest describes a request for Apple's finance report
// download endpoint.
//
// VendorNumber, RegionCode, and ReportDate are required; ReportType is also
// required on the wire by Apple and defaults to "FINANCIAL" when empty (may
// also be set to "FINANCE_DETAIL").
//
// Reference: https://developer.apple.com/documentation/appstoreconnectapi/download_finance_reports
type FinanceReportRequest struct {
	VendorNumber string
	RegionCode   string // e.g. "US", "Z1" (rest of world)
	ReportDate   string // e.g. "2025-03" for monthly financial
	ReportType   string // optional in struct; defaults to "FINANCIAL" on the wire
}

func buildSalesReportQuery(req SalesReportRequest) (*Query, error) {
	if isBlank(req.VendorNumber) {
		return nil, &ClientError{Message: "Reports.DownloadSalesReport: VendorNumber is required"}
	}
	if isBlank(req.ReportType) || isBlank(req.ReportSubType) || isBlank(req.Frequency) {
		return nil, &ClientError{Message: "Reports.DownloadSalesReport: ReportType, ReportSubType, and Frequency are required"}
	}
	q := NewQuery().
		Filter("vendorNumber", req.VendorNumber).
		Filter("reportType", req.ReportType).
		Filter("reportSubType", req.ReportSubType).
		Filter("frequency", req.Frequency)
	if req.ReportDate != "" {
		q = q.Filter("reportDate", req.ReportDate)
	}
	if req.Version != "" {
		q = q.Filter("version", req.Version)
	}
	return q, nil
}

func buildFinanceReportQuery(req FinanceReportRequest) (*Query, error) {
	if isBlank(req.VendorNumber) {
		return nil, &ClientError{Message: "Reports.DownloadFinanceReport: VendorNumber is required"}
	}
	if isBlank(req.RegionCode) || isBlank(req.ReportDate) {
		return nil, &ClientError{Message: "Reports.DownloadFinanceReport: RegionCode and ReportDate are required"}
	}
	reportType := req.ReportType
	if isBlank(reportType) {
		reportType = "FINANCIAL"
	}
	q := NewQuery().
		Filter("vendorNumber", req.VendorNumber).
		Filter("regionCode", req.RegionCode).
		Filter("reportDate", req.ReportDate).
		Filter("reportType", reportType)
	return q, nil
}

// DownloadSalesReport requests a sales report and returns its
// decompressed TSV bytes. The returned slice is the raw TSV as Apple
// serves it — the first line contains the column headers.
//
// For very large reports, prefer [ReportsService.DownloadSalesReportStream]
// to stream rows without buffering the full decompressed payload in memory.
//
// See https://developer.apple.com/documentation/appstoreconnectapi/download_sales_and_trends_reports
func (s *ReportsService) DownloadSalesReport(ctx context.Context, req SalesReportRequest) ([]byte, error) {
	q, err := buildSalesReportQuery(req)
	if err != nil {
		return nil, err
	}
	body, err := s.svc.doRaw(ctx, "GET", "/v1/salesReports", q)
	if err != nil {
		return nil, fmt.Errorf("download sales report: %w", err)
	}
	return body, nil
}

// DownloadSalesReportStream requests a sales report and returns a streaming
// io.ReadCloser yielding decompressed TSV bytes. Callers must close the reader.
func (s *ReportsService) DownloadSalesReportStream(ctx context.Context, req SalesReportRequest) (io.ReadCloser, error) {
	q, err := buildSalesReportQuery(req)
	if err != nil {
		return nil, err
	}
	rc, err := s.svc.doStream(ctx, "GET", "/v1/salesReports", q)
	if err != nil {
		return nil, fmt.Errorf("download sales report stream: %w", err)
	}
	return rc, nil
}

// DownloadFinanceReport requests a finance report and returns its
// decompressed TSV bytes.
//
// For very large reports, prefer [ReportsService.DownloadFinanceReportStream].
//
// See https://developer.apple.com/documentation/appstoreconnectapi/download_finance_reports
func (s *ReportsService) DownloadFinanceReport(ctx context.Context, req FinanceReportRequest) ([]byte, error) {
	q, err := buildFinanceReportQuery(req)
	if err != nil {
		return nil, err
	}
	body, err := s.svc.doRaw(ctx, "GET", "/v1/financeReports", q)
	if err != nil {
		return nil, fmt.Errorf("download finance report: %w", err)
	}
	return body, nil
}

// DownloadFinanceReportStream requests a finance report and returns a streaming
// io.ReadCloser yielding decompressed TSV bytes. Callers must close the reader.
func (s *ReportsService) DownloadFinanceReportStream(ctx context.Context, req FinanceReportRequest) (io.ReadCloser, error) {
	q, err := buildFinanceReportQuery(req)
	if err != nil {
		return nil, err
	}
	rc, err := s.svc.doStream(ctx, "GET", "/v1/financeReports", q)
	if err != nil {
		return nil, fmt.Errorf("download finance report stream: %w", err)
	}
	return rc, nil
}
