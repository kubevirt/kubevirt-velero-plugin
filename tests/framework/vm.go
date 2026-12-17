package framework

import (
	"context"
	"fmt"
	"strings"
	"time"

	ginkgo "github.com/onsi/ginkgo/v2"
	k8sv1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/utils/ptr"

	v1 "kubevirt.io/api/core/v1"
	"kubevirt.io/client-go/kubecli"
	cdiv1 "kubevirt.io/containerized-data-importer-api/pkg/apis/core/v1beta1"
	"kubevirt.io/kubevirt-velero-plugin/tests/framework/matcher"
)

const (
	alpineUrl               = "docker://quay.io/kubevirt/alpine-container-disk-demo:v1.6.0"
	alpineWithGuestAgentUrl = "docker://quay.io/kubevirt/alpine-with-test-tooling-container-disk:v0.57.1"
	fedoraWithGuestAgentUrl = "docker://quay.io/kubevirt/fedora-with-test-tooling-container-disk:v1.6.0"

	// Published for s390x since KubeVirt v1.8.0
	s390xGuestlessKernelImage = "quay.io/kubevirt/s390x-guestless-kernel:v1.9.0"
)

// DISKS for VMS
func NewDataVolumeForVmWithGuestAgentImage(dataVolumeName string, storageClass string) *cdiv1.DataVolume {
	nodePullMethod := cdiv1.RegistryPullNode
	containerDiskUrl := alpineWithGuestAgentUrl

	dvSpec := &cdiv1.DataVolume{
		ObjectMeta: metav1.ObjectMeta{
			Name:        dataVolumeName,
			Annotations: map[string]string{},
		},
		Spec: cdiv1.DataVolumeSpec{
			Source: &cdiv1.DataVolumeSource{
				Registry: &cdiv1.DataVolumeSourceRegistry{
					URL:        &containerDiskUrl,
					PullMethod: &nodePullMethod,
				},
			},
			PVC: &k8sv1.PersistentVolumeClaimSpec{
				AccessModes: []k8sv1.PersistentVolumeAccessMode{k8sv1.ReadWriteOnce},
				Resources: k8sv1.VolumeResourceRequirements{
					Requests: k8sv1.ResourceList{
						k8sv1.ResourceStorage: resource.MustParse("1Gi"),
					},
				},
			},
		},
	}
	if storageClass != "" {
		dvSpec.Spec.PVC.StorageClassName = &storageClass
	}

	return dvSpec
}

func NewDataVolumeForBlankRawImage(dataVolumeName, size string, storageClass string) *cdiv1.DataVolume {
	dvSpec := &cdiv1.DataVolume{
		ObjectMeta: metav1.ObjectMeta{
			Name:        dataVolumeName,
			Annotations: map[string]string{},
			Labels:      map[string]string{},
		},
		Spec: cdiv1.DataVolumeSpec{
			Source: &cdiv1.DataVolumeSource{
				Blank: &cdiv1.DataVolumeBlankImage{},
			},
			PVC: &k8sv1.PersistentVolumeClaimSpec{
				AccessModes: []k8sv1.PersistentVolumeAccessMode{k8sv1.ReadWriteOnce},
				Resources: k8sv1.VolumeResourceRequirements{
					Requests: k8sv1.ResourceList{
						k8sv1.ResourceStorage: resource.MustParse(size),
					},
				},
			},
		},
	}
	if storageClass != "" {
		dvSpec.Spec.PVC.StorageClassName = &storageClass
	}

	return dvSpec
}

// VMs
func CreateVmWithoutGuestAgent(vmName string, storageClassName string) *v1.VirtualMachine {
	return CreateVm(vmName, storageClassName, alpineUrl, "1Gi")
}

func CreateVmWithGuestAgent(vmName string, storageClassName string) *v1.VirtualMachine {
	return CreateVm(vmName, storageClassName, alpineWithGuestAgentUrl, "1Gi")
}

func CreateFedoraVmWithGuestAgent(vmName string, storageClassName string) *v1.VirtualMachine {
	return CreateVm(vmName, storageClassName, fedoraWithGuestAgentUrl, "5Gi")
}

func CreateVm(vmName string, storageClassName string, containerDiskUrl string, size string) *v1.VirtualMachine {
	var zero int64 = 0
	dataVolumeName := vmName + "-dv"

	networkData := `ethernets:
  eth0:
    addresses:
    - fd10:0:2::2/120
    dhcp4: true
    gateway6: fd10:0:2::1
    match: {}
    nameservers:
      addresses:
      - 10.96.0.10
      search:
      - default.svc.cluster.local
      - svc.cluster.local
      - cluster.local
version: 2`

	vmiSpec := v1.VirtualMachineInstanceSpec{
		Domain: v1.DomainSpec{
			Resources: v1.ResourceRequirements{
				Requests: k8sv1.ResourceList{
					k8sv1.ResourceName(k8sv1.ResourceMemory): resource.MustParse("256M"),
				},
			},
			Machine: &v1.Machine{
				Type: DefaultMachineType,
			},
			Devices: v1.Devices{
				Rng: &v1.Rng{},
				Disks: []v1.Disk{
					{
						Name: "volume0",
						DiskDevice: v1.DiskDevice{
							Disk: &v1.DiskTarget{
								Bus: "virtio",
							},
						},
					},
					{
						Name: "volume1",
						DiskDevice: v1.DiskDevice{
							Disk: &v1.DiskTarget{
								Bus: "virtio",
							},
						},
					},
				},
				Interfaces: []v1.Interface{{
					Name: "default",
					InterfaceBindingMethod: v1.InterfaceBindingMethod{
						Masquerade: &v1.InterfaceMasquerade{},
					},
				}},
			},
		},
		Networks: []v1.Network{{
			Name: "default",
			NetworkSource: v1.NetworkSource{
				Pod: &v1.PodNetwork{},
			},
		}},
		Volumes: []v1.Volume{
			{
				Name: "volume0",
				VolumeSource: v1.VolumeSource{
					DataVolume: &v1.DataVolumeSource{
						Name: dataVolumeName,
					},
				},
			},
			{
				Name: "volume1",
				VolumeSource: v1.VolumeSource{
					CloudInitNoCloud: &v1.CloudInitNoCloudSource{
						NetworkData: networkData,
					},
				},
			},
		},
		TerminationGracePeriodSeconds: &zero,
	}

	nodePullMethod := cdiv1.RegistryPullNode

	vmSpec := &v1.VirtualMachine{
		ObjectMeta: metav1.ObjectMeta{
			Name: vmName,
		},
		Spec: v1.VirtualMachineSpec{
			RunStrategy: ptr.To(v1.RunStrategyHalted),
			Template: &v1.VirtualMachineInstanceTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Name: vmName,
				},
				Spec: vmiSpec,
			},
			DataVolumeTemplates: []v1.DataVolumeTemplateSpec{
				{
					ObjectMeta: metav1.ObjectMeta{
						Name: dataVolumeName,
					},
					Spec: cdiv1.DataVolumeSpec{
						Source: &cdiv1.DataVolumeSource{
							Registry: &cdiv1.DataVolumeSourceRegistry{
								URL:        &containerDiskUrl,
								PullMethod: &nodePullMethod,
							},
						},
						PVC: &k8sv1.PersistentVolumeClaimSpec{
							AccessModes: []k8sv1.PersistentVolumeAccessMode{k8sv1.ReadWriteOnce},
							Resources: k8sv1.VolumeResourceRequirements{
								Requests: k8sv1.ResourceList{
									k8sv1.ResourceName(k8sv1.ResourceStorage): resource.MustParse(size),
								},
							},
						},
					},
				},
			},
		},
	}
	if storageClassName != "" {
		vmSpec.Spec.DataVolumeTemplates[0].Spec.PVC.StorageClassName = &storageClassName
	}
	return vmSpec
}

// ApplyGuestlessKernelBoot boots a VMI whose disks are all blank from a minimal guestless kernel when it uses an
// s390x machine type, since an s390x guest with nothing to boot panics instead of waiting like on x86 or arm64.
// It mirrors KubeVirt's libvmifact.NewGuestless. spec.Architecture is left to KubeVirt's defaulting webhook.
func ApplyGuestlessKernelBoot(spec *v1.VirtualMachineInstanceSpec) {
	if spec.Domain.Machine == nil || !strings.HasPrefix(spec.Domain.Machine.Type, s390xMachineType) {
		return
	}
	if spec.Domain.Firmware == nil {
		spec.Domain.Firmware = &v1.Firmware{}
	}
	spec.Domain.Firmware.KernelBoot = &v1.KernelBoot{
		Container: &v1.KernelBootContainer{
			Image:      s390xGuestlessKernelImage,
			KernelPath: "/boot/kernel",
		},
	}
}

func CreateVirtualMachineFromDefinition(client kubecli.KubevirtClient, namespace string, def *v1.VirtualMachine) (*v1.VirtualMachine, error) {
	var virtualMachine *v1.VirtualMachine
	err := wait.PollImmediate(pollInterval, waitTime, func() (bool, error) {
		var err error
		virtualMachine, err = client.VirtualMachine(namespace).Create(context.Background(), def, metav1.CreateOptions{})
		if err == nil || errors.IsAlreadyExists(err) {
			return true, nil
		}
		return false, err
	})
	if err != nil {
		return nil, err
	}
	return virtualMachine, nil
}

func CreateStartedVirtualMachine(client kubecli.KubevirtClient, namespace string, vmSpec *v1.VirtualMachine) (*v1.VirtualMachine, error) {
	_, err := CreateVirtualMachineFromDefinition(client, namespace, vmSpec)
	if err != nil {
		return nil, err
	}

	ginkgo.By("Starting VM")
	err = StartVirtualMachine(client, namespace, vmSpec.Name)
	if err != nil {
		return nil, err
	}

	return WaitVirtualMachineRunning(client, namespace, vmSpec.Name, vmSpec.Spec.DataVolumeTemplates[0].Name)
}

func WaitVirtualMachineRunning(client kubecli.KubevirtClient, namespace, vmName, dvName string) (*v1.VirtualMachine, error) {
	EventuallyDVWith(client, namespace, dvName, 180, matcher.HaveSucceeded())

	err := WaitForVirtualMachineInstancePhase(client, namespace, vmName, v1.Running)
	if err != nil {
		return nil, err
	}

	vm, err := GetVirtualMachine(client, namespace, vmName)
	if err != nil {
		return nil, err
	}

	return vm, nil
}

func CreateVirtualMachineInstanceFromDefinition(client kubecli.KubevirtClient, namespace string, def *v1.VirtualMachineInstance) (*v1.VirtualMachineInstance, error) {
	var virtualMachineInstance *v1.VirtualMachineInstance
	err := wait.PollImmediate(pollInterval, waitTime, func() (bool, error) {
		var err error
		virtualMachineInstance, err = client.VirtualMachineInstance(namespace).Create(context.Background(), def, metav1.CreateOptions{})
		if err == nil || errors.IsAlreadyExists(err) {
			return true, nil
		}
		return false, err
	})
	if err != nil {
		return nil, err
	}
	return virtualMachineInstance, nil
}

func DeleteVirtualMachineAndWait(client kubecli.KubevirtClient, namespace, name string) (bool, error) {
	var result bool
	err := wait.PollImmediate(pollInterval, waitTime, func() (bool, error) {
		err := client.VirtualMachine(namespace).Delete(context.Background(), name, metav1.DeleteOptions{})
		if err != nil && !errors.IsNotFound(err) {
			return false, err
		}
		_, err = client.VirtualMachine(namespace).Get(context.Background(), name, metav1.GetOptions{})
		if err != nil {
			if errors.IsNotFound(err) {
				result = true
				return true, nil
			}
			return false, err
		}
		return false, nil
	})
	return result, err
}

func DeleteVirtualMachine(client kubecli.KubevirtClient, namespace, name string) error {
	return wait.PollImmediate(pollInterval, waitTime, func() (bool, error) {
		propagationForeground := metav1.DeletePropagationForeground
		err := client.VirtualMachine(namespace).Delete(context.Background(), name, metav1.DeleteOptions{
			PropagationPolicy: &propagationForeground,
		})
		if errors.IsNotFound(err) {
			return true, nil
		}
		return false, err
	})
}

func DeleteVirtualMachineInstance(client kubecli.KubevirtClient, namespace, name string) error {
	return wait.PollImmediate(pollInterval, waitTime, func() (bool, error) {
		err := client.VirtualMachineInstance(namespace).Delete(context.Background(), name, metav1.DeleteOptions{})
		if errors.IsNotFound(err) {
			return true, nil
		}
		return false, err
	})
}

func WaitForVirtualMachineInstanceCondition(client kubecli.KubevirtClient, namespace, name string, conditionType v1.VirtualMachineInstanceConditionType) (bool, error) {
	ginkgo.By(fmt.Sprintf("Waiting for %s condition", conditionType))
	var result bool
	var lastConditions []v1.VirtualMachineInstanceCondition

	err := wait.PollImmediate(pollInterval, waitTime, func() (bool, error) {
		vmi, err := client.VirtualMachineInstance(namespace).Get(context.Background(), name, metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		lastConditions = vmi.Status.Conditions
		for _, condition := range vmi.Status.Conditions {
			if condition.Type == conditionType && condition.Status == k8sv1.ConditionTrue {
				result = true

				ginkgo.By(fmt.Sprintf(" got %s", conditionType))
				return true, nil
			}
		}

		return false, nil
	})

	if err != nil {
		condSummary := make([]string, 0, len(lastConditions))
		for _, c := range lastConditions {
			condSummary = append(condSummary, fmt.Sprintf("%s=%s", c.Type, c.Status))
		}
		return result, fmt.Errorf("VMI %s/%s condition %s not True within %v (last conditions: [%s]): %w",
			namespace, name, conditionType, waitTime, fmt.Sprintf("%s", condSummary), err)
	}
	return result, nil
}

const (
	schedulingStuckThreshold = 1 * time.Minute
	vmiPhaseExtendedWait     = 5 * time.Minute
)

func WaitForVirtualMachineInstancePhase(client kubecli.KubevirtClient, namespace, name string, phase v1.VirtualMachineInstancePhase) error {
	var schedulingSince *time.Time
	podDeleteAttempted := false
	lastObservedPhase := v1.VirtualMachineInstancePhase("unknown")

	err := wait.PollImmediate(pollInterval, vmiPhaseExtendedWait, func() (bool, error) {
		vmi, err := client.VirtualMachineInstance(namespace).Get(context.Background(), name, metav1.GetOptions{})
		if errors.IsNotFound(err) {
			lastObservedPhase = "NotFound"
			return false, nil
		}
		if err != nil {
			return false, err
		}

		lastObservedPhase = vmi.Status.Phase
		ginkgo.By(fmt.Sprintf("INFO: Waiting for status %s, got %s", phase, vmi.Status.Phase))

		if vmi.Status.Phase == v1.Scheduling && !podDeleteAttempted {
			now := time.Now()
			if schedulingSince == nil {
				schedulingSince = &now
			}
			if time.Since(*schedulingSince) >= schedulingStuckThreshold {
				ginkgo.By(fmt.Sprintf("INFO: VMI %s stuck in Scheduling for %v, deleting virt-launcher pod to force reschedule", name, time.Since(*schedulingSince)))
				podDeleteAttempted = true
				if delErr := deleteVirtLauncherPod(client, namespace, name); delErr != nil {
					ginkgo.By(fmt.Sprintf("WARN: Failed to delete virt-launcher pod for VMI %s: %v", name, delErr))
				}
			}
		} else if vmi.Status.Phase != v1.Scheduling {
			schedulingSince = nil
		}

		return vmi.Status.Phase == phase, nil
	})

	if err != nil {
		return fmt.Errorf("VMI %s/%s did not reach phase %s within %v (last observed phase: %s): %w",
			namespace, name, phase, vmiPhaseExtendedWait, lastObservedPhase, err)
	}
	return nil
}

func deleteVirtLauncherPod(client kubecli.KubevirtClient, namespace, vmiName string) error {
	pods, err := client.CoreV1().Pods(namespace).List(context.Background(), metav1.ListOptions{
		LabelSelector: "kubevirt.io=virt-launcher",
	})
	if err != nil {
		return fmt.Errorf("listing virt-launcher pods: %w", err)
	}

	for i := range pods.Items {
		if ann, ok := pods.Items[i].GetAnnotations()["kubevirt.io/domain"]; ok && ann == vmiName {
			zero := int64(0)
			ginkgo.By(fmt.Sprintf("INFO: Deleting stuck virt-launcher pod %s for VMI %s", pods.Items[i].Name, vmiName))
			return client.CoreV1().Pods(namespace).Delete(context.Background(), pods.Items[i].Name, metav1.DeleteOptions{
				GracePeriodSeconds: &zero,
			})
		}
	}

	return fmt.Errorf("no virt-launcher pod found for VMI %s", vmiName)
}

func WaitForVirtualMachineStatus(client kubecli.KubevirtClient, namespace, name string, statuses ...v1.VirtualMachinePrintableStatus) error {
	ginkgo.By(fmt.Sprintf("Waiting for any of %s statuses", statuses))
	lastObservedStatus := v1.VirtualMachinePrintableStatus("unknown")

	err := wait.PollImmediate(pollInterval, waitTime, func() (bool, error) {
		vm, err := client.VirtualMachine(namespace).Get(context.Background(), name, metav1.GetOptions{})
		if errors.IsNotFound(err) {
			lastObservedStatus = "NotFound"
			return false, nil
		}
		if err != nil {
			return false, err
		}

		lastObservedStatus = vm.Status.PrintableStatus
		for _, status := range statuses {
			if vm.Status.PrintableStatus == status {
				ginkgo.By(fmt.Sprintf(" got %s", status))
				return true, nil
			}
		}

		return false, nil
	})

	if err != nil {
		return fmt.Errorf("VM %s/%s did not reach any of %v within %v (last observed status: %s): %w",
			namespace, name, statuses, waitTime, lastObservedStatus, err)
	}
	return nil
}

func WaitForVirtualMachineInstanceStatus(client kubecli.KubevirtClient, namespace, name string, phase v1.VirtualMachineInstancePhase) error {
	lastObservedPhase := v1.VirtualMachineInstancePhase("unknown")

	err := wait.PollImmediate(pollInterval, waitTime, func() (bool, error) {
		vmi, err := client.VirtualMachineInstance(namespace).Get(context.Background(), name, metav1.GetOptions{})
		if errors.IsNotFound(err) {
			lastObservedPhase = "NotFound"
			return false, nil
		}
		if err != nil {
			return false, err
		}

		lastObservedPhase = vmi.Status.Phase
		return vmi.Status.Phase == phase, nil
	})

	if err != nil {
		return fmt.Errorf("VMI %s/%s did not reach phase %s within %v (last observed phase: %s): %w",
			namespace, name, phase, waitTime, lastObservedPhase, err)
	}
	return nil
}

func WaitVirtualMachineDeleted(client kubecli.KubevirtClient, namespace, name string) (bool, error) {
	var result bool
	err := wait.PollImmediate(pollInterval, waitTime, func() (bool, error) {
		_, err := client.VirtualMachine(namespace).Get(context.Background(), name, metav1.GetOptions{})
		if err != nil {
			if errors.IsNotFound(err) {
				result = true
				return true, nil
			}
			return false, err
		}
		return false, nil
	})
	return result, err
}

func StartVirtualMachine(client kubecli.KubevirtClient, namespace, name string) error {
	return client.VirtualMachine(namespace).Start(context.Background(), name, &v1.StartOptions{})
}

func PauseVirtualMachine(client kubecli.KubevirtClient, namespace, name string) error {
	return client.VirtualMachineInstance(namespace).Pause(context.Background(), name, &v1.PauseOptions{})
}

func StopVirtualMachine(client kubecli.KubevirtClient, namespace, name string) error {
	return client.VirtualMachine(namespace).Stop(context.Background(), name, &v1.StopOptions{})
}

func GetVirtualMachine(client kubecli.KubevirtClient, namespace, name string) (*v1.VirtualMachine, error) {
	return client.VirtualMachine(namespace).Get(context.Background(), name, metav1.GetOptions{})
}

func GetVirtualMachineInstance(client kubecli.KubevirtClient, namespace, name string) (*v1.VirtualMachineInstance, error) {
	return client.VirtualMachineInstance(namespace).Get(context.Background(), name, metav1.GetOptions{})
}
