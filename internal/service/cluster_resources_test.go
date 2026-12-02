package service

import (
	"testing"

	"aero-kube/internal/model"
)

func TestMatchesPodStatusFilter(t *testing.T) {
	cases := []struct {
		name   string
		item   model.PodItem
		filter string
		want   bool
	}{
		{
			name:   "empty filter matches any pod",
			item:   model.PodItem{Status: "Completed", Phase: "Succeeded"},
			filter: "",
			want:   true,
		},
		{
			name:   "running matches running pod",
			item:   model.PodItem{Status: "Running", Phase: "Running"},
			filter: "running",
			want:   true,
		},
		{
			name:   "running excludes crashloopbackoff even with Running phase",
			item:   model.PodItem{Status: "CrashLoopBackOff", Phase: "Running"},
			filter: "running",
			want:   false,
		},
		{
			name:   "succeeded matches Completed job pod",
			item:   model.PodItem{Status: "Completed", Phase: "Succeeded"},
			filter: "succeeded",
			want:   true,
		},
		{
			name:   "completed matches Succeeded phase pod",
			item:   model.PodItem{Status: "Succeeded", Phase: "Succeeded"},
			filter: "completed",
			want:   true,
		},
		{
			name:   "pending matches ContainerCreating pod",
			item:   model.PodItem{Status: "ContainerCreating", Phase: "Pending"},
			filter: "pending",
			want:   true,
		},
		{
			name:   "pending matches Init container pod",
			item:   model.PodItem{Status: "Init:0/1", Phase: "Pending"},
			filter: "pending",
			want:   true,
		},
		{
			name:   "failed matches Failed phase and OOMKilled",
			item:   model.PodItem{Status: "OOMKilled", Phase: "Failed"},
			filter: "failed",
			want:   true,
		},
		{
			name:   "failed matches ExitCode status",
			item:   model.PodItem{Status: "ExitCode:137", Phase: "Running"},
			filter: "failed",
			want:   true,
		},
		{
			name:   "imagepullbackoff matches ErrImagePull and Init:ImagePullBackOff",
			item:   model.PodItem{Status: "ErrImagePull", Phase: "Pending"},
			filter: "imagepullbackoff",
			want:   true,
		},
		{
			name:   "crashloopbackoff matches Init:CrashLoopBackOff",
			item:   model.PodItem{Status: "Init:CrashLoopBackOff", Phase: "Pending"},
			filter: "crashloopbackoff",
			want:   true,
		},
		{
			name:   "terminating pod only matches terminating filter",
			item:   model.PodItem{Status: "Terminating", Phase: "Succeeded"},
			filter: "succeeded",
			want:   false,
		},
		{
			name:   "terminating pod matches terminating filter",
			item:   model.PodItem{Status: "Terminating", Phase: "Running"},
			filter: "terminating",
			want:   true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := matchesPodStatusFilter(tc.item, tc.filter); got != tc.want {
				t.Fatalf("matchesPodStatusFilter(%+v, %q) = %v, want %v", tc.item, tc.filter, got, tc.want)
			}
		})
	}
}
