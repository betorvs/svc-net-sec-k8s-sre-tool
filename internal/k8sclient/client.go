package k8sclient

import (
	"log/slog"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

type K8S struct {
	client kubernetes.Interface
	logger *slog.Logger
}

func New(inCluster bool, logger *slog.Logger) (K8S, error) {
	var clientConfig *rest.Config
	if inCluster {
		config, err := rest.InClusterConfig()
		if err != nil {
			return K8S{}, err
		}
		clientConfig = config
	} else {
		loadingRules := clientcmd.NewDefaultClientConfigLoadingRules()
		configOverrides := &clientcmd.ConfigOverrides{}
		kubeConfig := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loadingRules, configOverrides)
		config, err := kubeConfig.ClientConfig()
		if err != nil {
			return K8S{}, err
		}
		clientConfig = config
	}
	clientset, err := kubernetes.NewForConfig(clientConfig)
	if err != nil {
		return K8S{}, err
	}
	return K8S{
		client: clientset,
		logger: logger,
	}, nil
}
