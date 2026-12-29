# Dify Enterprise
This is a project for Dify Enterprise backend.

# Requirements
- go >= 1.20

# Quick Start
You need to run Dify services before running this project.

```
make run
```

You can now access the server at http://localhost:8082

# How to get the cluster id

## Requirements
1. Dify enterprise service must be running
2. Execute the following command on the Dify host node 

### Single node
```
docker ps -a | grep dify-enterprise | grep -v frontend | awk '{print $1}' | xargs -I name docker exec name /app/clusterid
```
### K8s cluster
```
kubectl get po | grep dify-enterprise | grep -v frontend | awk '{print $1}' | xargs -I name kubectl exec name -- /app/clusterid
```

## Unconventional situations
1. Find the Dify enterprise container ID
2. Enter the container namespace (using ``` docker exec ``` or ``` kubectl exec ```)
3. Execute ``` /app/clusterid ```
