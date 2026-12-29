## Create secret  

[create secret](../../docs/How-to-generate-connector-secret.md)

## Example CR yaml

```
apiVersion: enterprise.dify.ai/v1
kind: DifyPlugin
metadata:
  name: plugin-example
  namespace: default
spec:
  builder:
    githubAction:
      actionFilename: ""
      branch: ""
      ctxPath: ""
      image: ""
      githubAccessToken: ""
      app:
        appId: 0
        installationId: 0
        privateKeyFile: ""
      localS3:
        accessKey: ""
        bucket: ""
        region: ""
        secretKey: ""
      registry:
        imageName: ""
        imagePrefix: ""
        imageTag: ""
      remoteS3:
        accessKey: ""
        bucket: ""
        region: ""
        secretKey: ""
      repoName: ""
    imageRepo: docker
    kaniko:
      ctxPath: dify-plugin/c4bf330cb03649cd0b4fcf7dc90953a5.tar
      image: gcr.io/kaniko-project/executor:latest
      localS3:
        accessKey: minio
        bucket: dify-plugin
        endpoint: dify-minio.default:9000
        region: us-east-1
        secretKey: difyai123456
      registry:
        imageName: sandboxfusion-c4bf330cb03649cd0b4fcf7dc90953a5
        imagePrefix: docker.io/yourname
        imageTag: 0.0.1
    name: kaniko
    secret: regcred
  runner:
    daemonURL: ""
    k8sPod:
      image: docker.io/yourname/sandboxfusion-c4bf330cb03649cd0b4fcf7dc90953a5:0.0.1
      replica: 1
    lambda:
      accessKey: ""
      functionMemorySize: 0
      functionName: ""
      functionTimeout: 0
      image: ""
      keepAliveDuration: 0
      region: ""
      registry:
        imageName: ""
        imagePrefix: ""
        imageTag: ""
      secretKey: ""
    name: k8s
    secret: regcred

```
