package compat

import (
	"context"
	"testing"

	"github.com/supanadit/forge/domain"
)

type stubProfileReader struct{ prof domain.ABIProfile }

func (s stubProfileReader) ReadProfile(string) (domain.ABIProfile, error) { return s.prof, nil }

type stubReceiptReader struct{ recs []domain.PackageReceipt }

func (s stubReceiptReader) ReadReceipts(string) ([]domain.PackageReceipt, error) { return s.recs, nil }

func TestService_Verify_DetectsMuslAndAllowsStatic(t *testing.T) {
	svc := NewService(
		stubProfileReader{prof: domain.ABIProfile{ABI: "glibc236", Arch: "amd64", Libc: "glibc", LibcVersion: "2.36"}},
		stubReceiptReader{recs: []domain.PackageReceipt{
			{Name: "zig-static", Arch: "amd64", Libc: "static"},
			{Name: "musl-app", Arch: "amd64", ABI: "musl12", Libc: "musl"},
		}},
	)
	rep, err := svc.Verify(context.Background(), domain.VerifyRequest{Root: "/tmp/rootfs"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rep.Checked != 2 || len(rep.Issues) != 1 || rep.Issues[0].Kind != "libc_mismatch" {
		t.Fatalf("unexpected report: %+v", rep)
	}
}

func TestService_Verify_RejectsInvalidCompatMode(t *testing.T) {
	svc := NewService(stubProfileReader{}, stubReceiptReader{})
	if _, err := svc.Verify(context.Background(), domain.VerifyRequest{Compat: "yolo"}); err == nil {
		t.Fatalf("expected error for invalid compat mode")
	}
}
