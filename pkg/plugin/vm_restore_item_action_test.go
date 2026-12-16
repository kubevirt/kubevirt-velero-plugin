package plugin

import (
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	velerov1 "github.com/velero-io/velero/pkg/apis/velero/v1"
	"github.com/velero-io/velero/pkg/plugin/velero"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestVmRestoreExecute(t *testing.T) {
	input := velero.RestoreItemActionExecuteInput{
		Item: &unstructured.Unstructured{
			Object: map[string]interface{}{
				"apiVersion": "kubevirt.io/v1alpha3",
				"kind":       "VirtualMachine",
				"metadata": map[string]interface{}{
					"name": "test-vm",
				},
				"spec": map[string]interface{}{
					"runStrategy": "Always",
					"dataVolumeTemplates": []map[string]interface{}{
						{"metadata": map[string]interface{}{
							"name": "test-dv-1",
						},
						},
						{"metadata": map[string]interface{}{
							"name": "test-dv-2",
						},
						},
					},
					"template": map[string]interface{}{
						"spec": map[string]interface{}{
							"volumes": []map[string]interface{}{
								{
									"dataVolume": map[string]interface{}{
										"name": "test-dv-1",
									},
								},
								{
									"dataVolume": map[string]interface{}{
										"name": "test-dv-2",
									},
								},
							},
							"domain": map[string]interface{}{
								"firmware": map[string]interface{}{
									"uuid": "original-uuid",
								},
							},
						},
					},
				},
			},
		},
		Restore: &velerov1.Restore{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "test-restore",
				Namespace: "default",
			},
			Spec: velerov1.RestoreSpec{
				IncludedNamespaces: []string{"default"},
			},
		},
	}

	logrus.SetLevel(logrus.InfoLevel)
	action := NewVMRestoreItemAction(logrus.StandardLogger())
	t.Run("Running VM should be restored running", func(t *testing.T) {
		output, err := action.Execute(&input)
		assert.Nil(t, err)

		spec := output.UpdatedItem.UnstructuredContent()["spec"].(map[string]interface{})
		assert.Equal(t, "Always", spec["runStrategy"])
	})

	t.Run("Stopped VM should be restored stopped", func(t *testing.T) {
		spec := input.Item.UnstructuredContent()["spec"].(map[string]interface{})
		spec["runStrategy"] = "Halted"
		output, err := action.Execute(&input)
		assert.Nil(t, err)

		spec = output.UpdatedItem.UnstructuredContent()["spec"].(map[string]interface{})
		assert.Equal(t, "Halted", spec["runStrategy"])
	})

	t.Run("Stopped VM should be restored running when using appropriate label", func(t *testing.T) {
		spec := input.Item.UnstructuredContent()["spec"].(map[string]interface{})
		spec["runStrategy"] = "Halted"
		input.Restore.Labels = map[string]string{"velero.kubevirt.io/restore-run-strategy": "Always"}
		output, err := action.Execute(&input)
		assert.Nil(t, err)

		spec = output.UpdatedItem.UnstructuredContent()["spec"].(map[string]interface{})
		assert.Equal(t, "Always", spec["runStrategy"])
	})

	t.Run("Running VM should be restored stopped when using appropriate label", func(t *testing.T) {
		spec := input.Item.UnstructuredContent()["spec"].(map[string]interface{})
		spec["runStrategy"] = "Always"
		input.Restore.Labels = map[string]string{"velero.kubevirt.io/restore-run-strategy": "Halted"}
		output, err := action.Execute(&input)
		assert.Nil(t, err)

		spec = output.UpdatedItem.UnstructuredContent()["spec"].(map[string]interface{})
		assert.Equal(t, "Halted", spec["runStrategy"])
	})

	t.Run("Running field should be cleared when run strategy annotation", func(t *testing.T) {
		spec := input.Item.UnstructuredContent()["spec"].(map[string]interface{})
		spec["running"] = true
		spec["runStrategy"] = ""
		input.Restore.Labels = map[string]string{"velero.kubevirt.io/restore-run-strategy": "Halted"}
		output, err := action.Execute(&input)
		assert.Nil(t, err)

		spec = output.UpdatedItem.UnstructuredContent()["spec"].(map[string]interface{})
		assert.Equal(t, "Halted", spec["runStrategy"])
		assert.Nil(t, spec["running"])
	})

	t.Run("New firmware UUID should be generated when using appropriate label", func(t *testing.T) {
		input.Restore.Labels = map[string]string{"velero.kubevirt.io/generate-new-firmware-uuid": "true"}
		originalUUID := input.Item.UnstructuredContent()["spec"].(map[string]interface{})["template"].(map[string]interface{})["spec"].(map[string]interface{})["domain"].(map[string]interface{})["firmware"].(map[string]interface{})["uuid"].(string)
		output, err := action.Execute(&input)
		assert.Nil(t, err)

		spec := output.UpdatedItem.UnstructuredContent()["spec"].(map[string]interface{})
		domain := spec["template"].(map[string]interface{})["spec"].(map[string]interface{})["domain"].(map[string]interface{})
		firmware := domain["firmware"].(map[string]interface{})
		newUUID := firmware["uuid"].(string)

		assert.NotEqual(t, originalUUID, newUUID)
		assert.NotEmpty(t, newUUID)
	})

	t.Run("VM should return DVs as additional items", func(t *testing.T) {
		output, _ := action.Execute(&input)

		dvs := output.AdditionalItems
		assert.Equal(t, 4, len(dvs))
		assert.Equal(t, "test-dv-1", dvs[0].Name)
		assert.Equal(t, "test-dv-1", dvs[1].Name)
		assert.Equal(t, "test-dv-2", dvs[2].Name)
		assert.Equal(t, "test-dv-2", dvs[3].Name)
	})
}

func TestVmRestoreExecuteRemapsDataVolumeTemplateNamespace(t *testing.T) {
	input := velero.RestoreItemActionExecuteInput{
		Item: &unstructured.Unstructured{
			Object: map[string]interface{}{
				"apiVersion": "kubevirt.io/v1",
				"kind":       "VirtualMachine",
				"metadata": map[string]interface{}{
					"name":      "test-vm",
					"namespace": "src-ns",
				},
				"spec": map[string]interface{}{
					"runStrategy": "Always",
					"dataVolumeTemplates": []interface{}{
						map[string]interface{}{
							"metadata": map[string]interface{}{
								"name":      "test-dv-1",
								"namespace": "src-ns",
							},
							"spec": map[string]interface{}{
								"source": map[string]interface{}{
									"pvc": map[string]interface{}{
										"name":      "src-pvc",
										"namespace": "src-ns",
									},
								},
							},
						},
					},
					"template": map[string]interface{}{
						"spec": map[string]interface{}{
							"volumes": []interface{}{
								map[string]interface{}{
									"dataVolume": map[string]interface{}{
										"name": "test-dv-1",
									},
								},
							},
						},
					},
				},
			},
		},
		Restore: &velerov1.Restore{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "test-restore",
				Namespace: "dst-ns",
			},
			Spec: velerov1.RestoreSpec{
				NamespaceMapping: map[string]string{"src-ns": "dst-ns"},
			},
		},
	}

	action := NewVMRestoreItemAction(logrus.StandardLogger())
	output, err := action.Execute(&input)
	assert.NoError(t, err)

	dvts, found, err := unstructured.NestedSlice(output.UpdatedItem.UnstructuredContent(), "spec", "dataVolumeTemplates")
	assert.NoError(t, err)
	assert.True(t, found)
	assert.Len(t, dvts, 1)

	dvt := dvts[0].(map[string]interface{})
	metadata := dvt["metadata"].(map[string]interface{})
	assert.Equal(t, "dst-ns", metadata["namespace"], "dataVolumeTemplate metadata.namespace should follow the restore namespace mapping")

	source := dvt["spec"].(map[string]interface{})["source"].(map[string]interface{})
	pvc := source["pvc"].(map[string]interface{})
	assert.Equal(t, "dst-ns", pvc["namespace"], "dataVolumeTemplate PVC source namespace should follow the restore namespace mapping")
}
