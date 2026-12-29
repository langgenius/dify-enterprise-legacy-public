pkg=$1
target_version=$2
dify_version=$(pip list | grep ${pkg} | awk '{print $2}')
result=$(python -c "from packaging.version import Version; print(0 if Version('$dify_version') > Version('$target_version') else 1)")
echo $result
