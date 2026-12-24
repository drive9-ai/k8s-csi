//go:build ignore

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	utilyaml "k8s.io/apimachinery/pkg/util/yaml"
)

type fileContract struct {
	path      string
	required  []string
	forbidden []string
}

var failures int

func main() {
	checkTextContracts()
	checkSharedPVCExample()
	checkNodeManifest()
	checkControllerManifest()
	checkCOSOverlay()
	if failures != 0 {
		fmt.Fprintf(os.Stderr, "manifest-check: %d failure(s)\n", failures)
		os.Exit(1)
	}
	fmt.Println("manifest-check: ok")
}

func checkTextContracts() {
	contracts := []fileContract{
		{
			path: "deploy/kubernetes/storageclass.yaml",
			required: []string{
				"  name: drive9-rwo", "provisioner: csi.drive9.ai",
				"parameters: {}", "reclaimPolicy: Retain",
				"volumeBindingMode: WaitForFirstConsumer",
				"allowVolumeExpansion: false",
			},
			forbidden: []string{
				"csi.storage.k8s.io/provisioner-secret-name",
				"csi.storage.k8s.io/provisioner-secret-namespace",
				"csi.storage.k8s.io/node-stage-secret-name",
				"csi.storage.k8s.io/node-stage-secret-namespace",
				"${pvc.name}", "${pvc.namespace}",
				"remoteRootPrefix:", "remoteRoot:", "profile:",
				"attrTTL:", "entryTTL:", "dirTTL:",
				"perfEnabled:", "gvisorCompat:",
				"localOnlyPatterns:", "remoteOnlyPatterns:", "appendLogPatterns:",
				"readdirPrefetch:",
				"readdirPrefetchMaxFiles:",
				"readdirPrefetchMaxFileBytes:",
				"readAheadKB:", "readdirPrefetchMaxBytes:", "writebackBatchWindow:",
			},
		},
		{
			path: "deploy/kubernetes/volumeattributesclass.yaml",
			required: []string{
				"  name: drive9-coding-agent", "driverName: csi.drive9.ai",
				"  profile: coding-agent",
				"  gvisorCompat: \"false\"",
				"  attrTTL: 30s", "  entryTTL: 30s", "  dirTTL: 30s",
				"  perfEnabled: \"false\"",
			},
			forbidden: []string{
				"durability:",
				"localOnlyPatterns:", "remoteOnlyPatterns:", "appendLogPatterns:",
				"readdirPrefetch:", "readdirPrefetchMaxFiles:",
				"readdirPrefetchMaxFileBytes:",
				"readAheadKB:", "readdirPrefetchMaxBytes:", "writebackBatchWindow:",
			},
		},
		{
			path: "deploy/kubernetes/storageclass-rwx.yaml",
			required: []string{
				"kind: StorageClass", "  name: drive9-rwx",
				"provisioner: csi.drive9.ai", "parameters: {}",
				"reclaimPolicy: Retain",
				"volumeBindingMode: WaitForFirstConsumer",
				"allowVolumeExpansion: false",
			},
			forbidden: []string{
				"apiKey", "server:", "secret", "profile:", "durability:",
				"gvisorCompat:", "localOnlyPatterns:", "remoteOnlyPatterns:", "appendLogPatterns:",
			},
		},
		{
			path: "deploy/kubernetes/kustomization.yaml",
			required: []string{
				"storageclass.yaml", "volumeattributesclass.yaml",
				"storageclass-rwx.yaml",
			},
			forbidden: []string{
				"volumeattributesclass-rwx.yaml", "volumeattributesclass-append-log.example.yaml",
				"secret.example.yaml", "shared-pvc.example.yaml",
			},
		},
		{
			path: "deploy/kubernetes/controller.yaml",
			required: []string{
				"registry.k8s.io/sig-storage/csi-provisioner:v6.3.0",
				"--feature-gates=VolumeAttributesClass=true",
				"--recover-node-mounts=disabled",
			},
		},
		{
			path: "deploy/sidecar/deployment.yaml",
			required: []string{
				"terminationGracePeriodSeconds: 60",
				"registry.invalid/drive9-csi:unpublished",
				"exec /usr/local/bin/drive9 mount", "--supervise-foreground",
				"--stop-timeout=30s", "--direct-mount-strict",
				"DRIVE9_ATTR_TTL", "DRIVE9_ENTRY_TTL", "DRIVE9_DIR_TTL",
				"--attr-ttl", "--entry-ttl", "--dir-ttl", "value: 30s",
				"DRIVE9_PERF_ENABLED",
				"DRIVE9_MOUNT_GVISOR_COMPAT",
				"DRIVE9_MOUNT_LOCAL_ONLY_PATTERNS",
				"DRIVE9_MOUNT_REMOTE_ONLY_PATTERNS",
				"- name: DRIVE9_MOUNT_APPEND_LOG_PATTERNS\n              value: \"\"",
				"set -- --perf-dir /perf", "mountPath: /perf",
				"path: /var/lib/drive9-sidecar/demo/perf",
				"value: \"false\"", "DRIVE9_READDIR_PREFETCH",
				"DRIVE9_READDIR_PREFETCH_MAX_FILES",
				"DRIVE9_READDIR_PREFETCH_MAX_FILE_BYTES",
				"DRIVE9_READDIR_PREFETCH_MAX_BYTES",
				"DRIVE9_WRITEBACK_BATCH_WINDOW", "--readdir-prefetch",
				"--readdir-prefetch-max-files",
				"--readdir-prefetch-max-file-bytes",
				"--readdir-prefetch-max-bytes", "--writeback-batch-window",
			},
			forbidden: []string{
				"ghcr.io/drive9-ai/drive9-csi:", "exec drive9 mount",
				"supervise-sidecar-mount", "--foreground",
				"DRIVE9_PERF_DIR", "- name: DRIVE9_READDIR_PREFETCH",
				"- name: DRIVE9_READDIR_PREFETCH_MAX_FILES",
				"- name: DRIVE9_READDIR_PREFETCH_MAX_FILE_BYTES",
				"- name: DRIVE9_READDIR_PREFETCH_MAX_BYTES",
				"- name: DRIVE9_WRITEBACK_BATCH_WINDOW",
			},
		},
		{
			path: "deploy/kubernetes/node.yaml",
			required: []string{
				"DRIVE9_CSI_NODE_NAME", "fieldPath: spec.nodeName",
				"DRIVE9_CSI_POD_NAME", "fieldPath: metadata.name",
				"--recover-node-mounts=enabled",
				"terminationGracePeriodSeconds: 120",
			},
			forbidden: []string{"--fusermount-source", "DRIVE9_MOUNT_APPEND_LOG_PATTERNS"},
		},
		{
			path: "Dockerfile",
			required: []string{
				"FROM --platform=$TARGETPLATFORM debian:bookworm-slim AS runtime",
				"mount_help=\"$(/usr/local/bin/drive9 mount --supervise-foreground --direct-mount-strict --help 2>&1)\"",
				"grep -F -- '-supervise-foreground'",
				"grep -F -- '-gvisor-compat'",
				"grep -F -- '-local-only '",
				"grep -F -- '-remote-only '",
				"grep -F -- '-append-log '",
				"grep -F -- 'DRIVE9_MOUNT_GVISOR_COMPAT'",
				"grep -F -- 'DRIVE9_MOUNT_LOCAL_ONLY_PATTERNS'",
				"grep -F -- 'DRIVE9_MOUNT_REMOTE_ONLY_PATTERNS'",
				"grep -F -- 'DRIVE9_MOUNT_APPEND_LOG_PATTERNS'",
				"grep -F -- '-profile '", "grep -F -- '-durability '",
				"COPY hack/drive9-csi-upload-perf.sh ",
				"/usr/local/bin/drive9-csi-upload-perf",
				"chmod +x /usr/local/bin/drive9-csi-upload-perf",
				"COPY hack/drive9-csi-prepare-cos-exec.sh /usr/local/bin/drive9-csi-prepare-cos-exec",
				"chmod +x /usr/local/bin/drive9-csi-prepare-cos-exec",
			},
			forbidden: []string{"fuse3", "/etc/fuse.conf", "user_allow_other"},
		},
		{
			path: "deploy/kubernetes/rbac.yaml",
			required: []string{
				"resources: [\"secrets\"]", "verbs: [\"get\"]",
				"volumeattributesclasses", "name: drive9-csi-node",
				"resources: [\"persistentvolumes\"]",
				"verbs: [\"get\", \"list\"]",
			},
		},
		{
			path: "deploy/examples/kubernetes/pvc.example.yaml",
			required: []string{
				"drive9.ai/secret-name:",
				"volumeAttributesClassName: drive9-coding-agent-tuned",
			},
		},
		{
			path: "deploy/examples/kubernetes/volumeattributesclass-path-policy.example.yaml",
			required: []string{
				"kind: VolumeAttributesClass",
				"  name: drive9-gvisor-persistent-tmp",
				"driverName: csi.drive9.ai",
				"  profile: coding-agent",
				"  gvisorCompat: \"true\"",
				"  localOnlyPatterns: |-",
				"    **/local-build-cache/**",
				"  remoteOnlyPatterns: |-",
				"    **/tmp/**", "    **/.tmp/**",
			},
			forbidden: []string{"apiKey", "server:"},
		},
		{
			path: "deploy/examples/kubernetes/volumeattributesclass-append-log.example.yaml",
			required: []string{
				"apiVersion: storage.k8s.io/v1", "kind: VolumeAttributesClass",
				"  name: drive9-append-log", "driverName: csi.drive9.ai",
				"  profile: none", "  appendLogPatterns: |-",
				"    data/app.db-wal", "    logs/events.log",
			},
			forbidden: []string{"apiKey", "server:", "localOnlyPatterns:", "remoteOnlyPatterns:", "durability:"},
		},
		{
			path: "deploy/examples/kubernetes/volumeattributesclass.example.yaml",
			required: []string{
				"kind: VolumeAttributesClass",
				"  name: drive9-coding-agent-tuned",
				"  profile: coding-agent",
				"  gvisorCompat: \"false\"",
			},
			forbidden: []string{
				"localOnlyPatterns:", "remoteOnlyPatterns:", "appendLogPatterns:",
			},
		},
		{
			path: "deploy/examples/kubernetes/shared-pvc.example.yaml",
			required: []string{
				"kind: Namespace",
				"kind: StorageClass",
				"kind: Secret",
				"kind: PersistentVolumeClaim",
				"kind: Deployment",
				"namespace: drive9-shared-pvc-example",
				"apiKey: replace-with-drive9-api-key",
				"name: drive9-workspace-shared",
				"name: drive9-workspace-writer",
				"storageClassName: drive9-shared-pvc-example",
				"claimName: drive9-workspace-shared",
				"replicas: 2",
				"    - ReadWriteMany",
				"fieldPath: metadata.name",
				"${POD_NAME}.txt",
			},
			forbidden: []string{
				"ReadWriteOnce", "kind: VolumeAttributesClass",
				"volumeAttributesClassName:", "profile:", "durability:",
				"\nkind: Pod\n",
				"\n      affinity:", "podAffinity:", "podAntiAffinity:",
				"topologyKey:",
				"drive9-workspace-reader", "readOnly: true",
			},
		},
		{
			path: "deploy/examples/kubernetes/README.md",
			required: []string{
				"shared-pvc.example.yaml",
				"volumeattributesclass-path-policy.example.yaml",
				"volumeattributesclass-append-log.example.yaml", "drive9-append-log",
				"drive9-gvisor-persistent-tmp",
				"kubectl apply -k deploy/overlays/local",
				"kubectl apply -f deploy/examples/kubernetes/shared-pvc.example.yaml",
				"`ReadWriteMany`", "adds no RWX-specific",
				"same node or different nodes",
				"does not add a data-consistency policy for RWX",
				"does not provide distributed locks",
				"Resources in the Single-File Example",
				"The example StorageClass uses `Retain`",
			},
			forbidden: []string{
				"SINGLE_NODE_MULTI_WRITER", "same-node sharing example",
				"required pod affinity",
			},
		},
		{
			path: "README.md",
			required: []string{
				"`ReadWriteMany` adds no `profile` or `durability` requirements or defaults",
				"does not provide distributed file locks",
				"does not merge concurrent writes to the same file",
			},
			forbidden: []string{
				"No snapshots, expansion, RWX, or automatic tenant provisioning.",
				"it is not a `ReadWriteMany` or cross-node example",
			},
		},
		{
			path:      "deploy/examples/kubernetes/secret.example.yaml",
			forbidden: []string{"namespace: drive9-csi", "drive9-csi-drive9-workspace"},
		},
		{
			path: "deploy/overlays/local/kustomization.yaml",
			required: []string{
				"resources:\n  - ../../kubernetes",
				"name: registry.invalid/drive9-csi",
				"newName: ghcr.io/drive9-ai/drive9-csi", "newTag: local",
			},
			forbidden: []string{"  - ../..\n", ":latest", "drive9-aff1023"},
		},
		{
			path:     "Makefile",
			required: []string{"kubectl apply -k deploy/overlays/local"},
		},
	}
	for _, contract := range contracts {
		body := readFile(contract.path)
		for _, required := range contract.required {
			if !strings.Contains(body, required) {
				failf("%s missing %q", contract.path, required)
			}
		}
		for _, forbidden := range contract.forbidden {
			if strings.Contains(body, forbidden) {
				failf("%s contains forbidden %q", contract.path, forbidden)
			}
		}
	}
}

func checkSharedPVCExample() {
	body := strings.TrimSpace(readFile(
		"deploy/examples/kubernetes/shared-pvc.example.yaml",
	))
	documents := strings.Split(body, "\n---\n")
	want := map[string]int{
		"Namespace": 1, "StorageClass": 1, "Secret": 1,
		"PersistentVolumeClaim": 1, "Deployment": 1,
	}
	if len(documents) != 5 {
		failf("shared PVC example document count = %d", len(documents))
	}
	for _, document := range documents {
		jsonBody, err := utilyaml.ToJSON([]byte(document))
		if err != nil {
			failf("convert shared PVC example document to JSON: %v", err)
			continue
		}
		var metadata struct {
			Kind string `json:"kind"`
		}
		if err := json.Unmarshal(jsonBody, &metadata); err != nil {
			failf("parse shared PVC example document: %v", err)
			continue
		}
		if want[metadata.Kind] != 1 {
			failf("shared PVC example has unexpected or duplicate kind %q",
				metadata.Kind)
			continue
		}
		want[metadata.Kind] = 0
	}
	for kind, count := range want {
		if count != 0 {
			failf("shared PVC example missing kind %q", kind)
		}
	}
}

func checkNodeManifest() {
	var daemonSet appsv1.DaemonSet
	decodeYAML("deploy/kubernetes/node.yaml", &daemonSet)
	pod := daemonSet.Spec.Template.Spec
	if pod.PriorityClassName != "system-node-critical" {
		failf("node priorityClassName = %q", pod.PriorityClassName)
	}
	if len(pod.InitContainers) != 1 {
		failf("node init container count = %d", len(pod.InitContainers))
		return
	}
	installer := pod.InitContainers[0]
	node, ok := findContainer(pod.Containers, "drive9-csi")
	if !ok {
		return
	}
	if installer.Name != "install-host-binaries" {
		failf("node init container = %q", installer.Name)
	}
	if installer.Image != node.Image {
		failf("installer image differs from node image")
	}
	wantInstallerArgs := []string{
		"install-host-binaries",
		"--host-state-dir=/var/lib/drive9-csi",
		"--drive9-source=/usr/local/bin/drive9",
		"--launcher-source=/usr/local/bin/drive9-csi-launcher",
	}
	if !slices.Equal(installer.Args, wantInstallerArgs) {
		failf("installer args = %v", installer.Args)
	}
	for _, arg := range []string{
		"--service-mode=node", "--recover-node-mounts=enabled",
	} {
		if !slices.Contains(node.Args, arg) {
			failf("node args missing %q", arg)
		}
	}
	bidirectional := corev1.MountPropagationBidirectional
	checkMount(installer, "state-dir", "/var/lib/drive9-csi", false, nil)
	checkMount(node, "kubelet-dir", "/var/lib/kubelet", false, &bidirectional)
	checkMount(node, "state-dir", "/var/lib/drive9-csi", false, nil)
	checkMount(node, "host-proc", "/host-proc", true, nil)
	checkMount(node, "host-runtime", "/run/drive9-csi", false, nil)
	checkMount(node, "dev-fuse", "/dev/fuse", false, nil)

	volumes := make(map[string]corev1.Volume, len(pod.Volumes))
	for _, volume := range pod.Volumes {
		volumes[volume.Name] = volume
	}
	checkHostPath(volumes, "kubelet-dir", "/var/lib/kubelet",
		corev1.HostPathDirectory)
	checkHostPath(volumes, "state-dir", "/var/lib/drive9-csi",
		corev1.HostPathDirectoryOrCreate)
	checkHostPath(volumes, "host-proc", "/proc", corev1.HostPathDirectory)
	checkHostPath(volumes, "host-runtime", "/run/drive9-csi",
		corev1.HostPathDirectoryOrCreate)
	checkHostPath(volumes, "dev-fuse", "/dev/fuse", corev1.HostPathCharDev)
	for role, image := range map[string]string{
		"node": node.Image, "installer": installer.Image,
	} {
		checkBaseImage(role, image)
	}
}

func checkControllerManifest() {
	var deployment appsv1.Deployment
	decodeYAML("deploy/kubernetes/controller.yaml", &deployment)
	pod := deployment.Spec.Template.Spec
	if len(pod.InitContainers) != 0 {
		failf("controller has %d init containers", len(pod.InitContainers))
	}
	controller, ok := findContainer(pod.Containers, "drive9-csi")
	if !ok {
		return
	}
	for _, arg := range []string{
		"--service-mode=controller", "--recover-node-mounts=disabled",
	} {
		if !slices.Contains(controller.Args, arg) {
			failf("controller args missing %q", arg)
		}
	}
	for _, mount := range controller.VolumeMounts {
		switch mount.Name {
		case "host-proc", "host-runtime", "state-dir", "dev-fuse", "kubelet-dir":
			failf("controller contains node-only mount %q", mount.Name)
		}
	}
	for _, volume := range pod.Volumes {
		if volume.HostPath != nil {
			failf("controller contains hostPath volume %q", volume.Name)
		}
	}
	checkBaseImage("controller", controller.Image)
}

func checkBaseImage(role string, image string) {
	if image != "registry.invalid/drive9-csi:unpublished" {
		failf("%s image = %q", role, image)
	}
}

func checkCOSOverlay() {
	var base appsv1.DaemonSet
	decodeYAML("deploy/kubernetes/node.yaml", &base)
	node, controller := renderCOSOverlay("deploy/overlays/gke-cos")
	if len(node.Spec.Template.Spec.InitContainers) != 2 {
		failf("COS overlay must have preparation followed by installer")
		return
	}
	preparer := node.Spec.Template.Spec.InitContainers[0]
	if preparer.Name != "prepare-cos-exec" || !slices.Equal(preparer.Command,
		[]string{"/usr/local/bin/drive9-csi-prepare-cos-exec"}) ||
		preparer.SecurityContext == nil || preparer.SecurityContext.Privileged == nil ||
		!*preparer.SecurityContext.Privileged {
		failf("COS preparation command or privilege is incorrect")
	}
	checkMount(preparer, "host-proc", "/host-proc", true, nil)
	want := base.Spec.Template.Spec.DeepCopy()
	want.InitContainers = append([]corev1.Container{preparer}, want.InitContainers...)
	if !reflect.DeepEqual(*want, node.Spec.Template.Spec) {
		failf("COS overlay changed base node settings beyond preparation")
	}
	checkBaseImage("COS preparation", preparer.Image)
	if driver, ok := findContainer(controller.Spec.Template.Spec.Containers, "drive9-csi"); ok {
		checkBaseImage("COS controller", driver.Image)
	}

	dir, err := os.MkdirTemp(".", ".cos-manifest-check-")
	if err != nil {
		failf("create COS image override: %v", err)
		return
	}
	defer os.RemoveAll(dir)
	const image = "ghcr.io/drive9-ai/drive9-csi:drive9-0123456-csi-abcdef0"
	override := "resources:\n  - ../deploy/overlays/gke-cos\nimages:\n  - name: registry.invalid/drive9-csi\n    newName: ghcr.io/drive9-ai/drive9-csi\n    newTag: drive9-0123456-csi-abcdef0\n"
	if err := os.WriteFile(filepath.Join(dir, "kustomization.yaml"), []byte(override), 0o600); err != nil {
		failf("write COS image override: %v", err)
		return
	}
	node, controller = renderCOSOverlay(dir)
	containers := append(node.Spec.Template.Spec.InitContainers, node.Spec.Template.Spec.Containers...)
	containers = append(containers, controller.Spec.Template.Spec.Containers...)
	count := 0
	for _, container := range containers {
		if container.Name == "prepare-cos-exec" || container.Name == "install-host-binaries" || container.Name == "drive9-csi" {
			count++
			if container.Image != image {
				failf("COS image override missed %s: %s", container.Name, container.Image)
			}
		}
	}
	if count != 4 {
		failf("COS image override covered %d CSI containers, want 4", count)
	}
}

func renderCOSOverlay(path string) (appsv1.DaemonSet, appsv1.Deployment) {
	var node appsv1.DaemonSet
	var controller appsv1.Deployment
	body, err := exec.Command("kustomize", "build", path).CombinedOutput()
	if err != nil {
		failf("render %s (requires kustomize): %v: %s", path, err, body)
		return node, controller
	}
	decoder := utilyaml.NewYAMLOrJSONDecoder(bytes.NewReader(body), 4096)
	for {
		var document json.RawMessage
		if err := decoder.Decode(&document); err != nil {
			if err != io.EOF {
				failf("decode rendered COS overlay: %v", err)
			}
			break
		}
		var metadata struct{ Kind string }
		if err := json.Unmarshal(document, &metadata); err != nil {
			failf("parse COS document kind: %v", err)
			continue
		}
		switch metadata.Kind {
		case "DaemonSet":
			if err := json.Unmarshal(document, &node); err != nil {
				failf("parse COS node: %v", err)
			}
		case "Deployment":
			if err := json.Unmarshal(document, &controller); err != nil {
				failf("parse COS controller: %v", err)
			}
		}
	}
	return node, controller
}

func findContainer(containers []corev1.Container, name string) (corev1.Container, bool) {
	for _, container := range containers {
		if container.Name == name {
			return container, true
		}
	}
	failf("missing container %q", name)
	return corev1.Container{}, false
}

func checkMount(
	container corev1.Container,
	name string,
	path string,
	readOnly bool,
	propagation *corev1.MountPropagationMode,
) {
	for _, mount := range container.VolumeMounts {
		if mount.Name != name {
			continue
		}
		if mount.MountPath != path || mount.ReadOnly != readOnly {
			failf("mount %s = %s readOnly=%t", name, mount.MountPath,
				mount.ReadOnly)
		}
		if !equalPropagation(mount.MountPropagation, propagation) {
			failf("mount %s propagation = %v", name, mount.MountPropagation)
		}
		return
	}
	failf("missing mount %q", name)
}

func equalPropagation(
	got *corev1.MountPropagationMode,
	want *corev1.MountPropagationMode,
) bool {
	if got == nil || want == nil {
		return got == nil && want == nil
	}
	return *got == *want
}

func checkHostPath(
	volumes map[string]corev1.Volume,
	name string,
	path string,
	kind corev1.HostPathType,
) {
	volume, ok := volumes[name]
	if !ok || volume.HostPath == nil {
		failf("missing hostPath volume %q", name)
		return
	}
	if volume.HostPath.Path != path || volume.HostPath.Type == nil ||
		*volume.HostPath.Type != kind {
		failf("hostPath %s = %#v", name, volume.HostPath)
	}
}

func decodeYAML(path string, target any) {
	body := readFile(path)
	jsonBody, err := utilyaml.ToJSON([]byte(body))
	if err != nil {
		failf("convert %s to JSON: %v", path, err)
		return
	}
	if err := json.Unmarshal(jsonBody, target); err != nil {
		failf("parse %s: %v", path, err)
	}
}

func readFile(path string) string {
	body, err := os.ReadFile(path)
	if err != nil {
		failf("read %s: %v", path, err)
		return ""
	}
	return string(body)
}

func failf(format string, args ...any) {
	failures++
	fmt.Fprintf(os.Stderr, "manifest-check: "+format+"\n", args...)
}
