## Create secret  
### In Linux
```
kubectl create secret generic image-repo-secret --from-file=.dockerconfigjson=~/.docker/config.json --from-file=config.json=~/.docker/config.json --type=kubernetes.io/dockerconfigjson
```

### Create by password
```
bash ./scripts/generate-secret.sh myuser mypass default https://index.docker.io/v1/
```
