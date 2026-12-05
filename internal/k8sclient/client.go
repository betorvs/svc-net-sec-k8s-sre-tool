package k8sclient

import (
	"fmt"
	"log/slog"
	"os"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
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
