package k8sclient

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type K8S struct {
	client *kubernetes.Clientset
	logger *slog.Logger
}

func New(inCluster bool, logger *slog.Logger) K8S {
	var clientConfig *rest.Config
	if inCluster {
		config, err := rest.InClusterConfig()
		if err != nil {
			panic(err.Error())
		}
		clientConfig = config
	} else {
		home := os.Getenv("HOME")
		kubeconfig := fmt.Sprintf("%s/%s", home, ".kube/config")
		// use the current context in kubeconfig
		config, err := clientcmd.BuildConfigFromFlags("", kubeconfig)
		if err != nil {
			panic(err.Error())
		}
		clientConfig = config
	}
	clientset, err := kubernetes.NewForConfig(clientConfig)
	if err != nil {
		panic(err.Error())
	}
	return K8S{
		client: clientset,
		logger: logger,
	}
}

func (c K8S) ListNetworkPolicies(ctx context.Context) ([]string, error) {
	netpol, err := c.client.NetworkingV1().NetworkPolicies("").List(ctx, metav1.ListOptions{})
	if err != nil {
		return []string{}, err
	}
	list := []string{}
	for _, np := range netpol.Items {
		list = append(list, fmt.Sprintf("%s-%s", np.Name, np.Namespace))
	}
	return list, nil
}
