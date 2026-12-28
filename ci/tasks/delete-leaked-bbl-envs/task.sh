#!/usr/bin/env bash
set -euo pipefail

[ -z "${DEBUG:-}" ] || set -x

aws_config="$(mktemp)"
cat > "${aws_config}" <<EOF
[profile pipeline]
role_arn = ${AWS_ROLE_ARN}
credential_source = Environment
region = ${AWS_REGION}
EOF

ec2() {
  AWS_CONFIG_FILE="${aws_config}" aws --profile pipeline ec2 "$@"
}

kms() {
  AWS_CONFIG_FILE="${aws_config}" aws --profile pipeline kms "$@"
}

comma_separated() {
  echo $1 | tr ' ' ','
}

delete_vpc() {
  local vpc="$1"
  local in_vpc="Name=vpc-id,Values=${vpc}"

  local instances volumes addresses
  instances="$(ec2 describe-instances --filters "${in_vpc}" \
    Name=instance-state-name,Values=pending,running,stopping,stopped \
    --query 'Reservations[].Instances[].InstanceId' --output text)"
  volumes="$(ec2 describe-instances --filters "${in_vpc}" \
    --query 'Reservations[].Instances[].BlockDeviceMappings[].Ebs.VolumeId' --output text)"
  addresses=""
  if [[ -n "${instances}" ]]; then
    # Older envs' jumpbox EIPs are untagged, so find them through their
    # instance before terminating it.
    addresses="$(ec2 describe-addresses --filters "Name=instance-id,Values=$(comma_separated "${instances}")" \
      --query 'Addresses[].AllocationId' --output text)"
    ec2 terminate-instances --instance-ids ${instances} > /dev/null
    ec2 wait instance-terminated --instance-ids ${instances}
  fi

  local nats
  nats="$(ec2 describe-nat-gateways --filter "${in_vpc}" Name=state,Values=pending,available,failed,deleting \
    --query 'NatGateways[].NatGatewayId' --output text)"
  if [[ -n "${nats}" ]]; then
    for nat in ${nats}; do
      ec2 delete-nat-gateway --nat-gateway-id "${nat}" > /dev/null
    done
    ec2 wait nat-gateway-deleted --nat-gateway-ids ${nats}
  fi

  for address in ${addresses}; do
    ec2 release-address --allocation-id "${address}"
  done

  if [[ -n "${volumes}" ]]; then
    for volume in $(ec2 describe-volumes --filters "Name=volume-id,Values=$(comma_separated "${volumes}")" Name=status,Values=available \
        --query 'Volumes[].VolumeId' --output text); do
      ec2 delete-volume --volume-id "${volume}"
    done
  fi

  for eni in $(ec2 describe-network-interfaces --filters "${in_vpc}" Name=status,Values=available \
      --query 'NetworkInterfaces[].NetworkInterfaceId' --output text); do
    ec2 delete-network-interface --network-interface-id "${eni}"
  done

  for igw in $(ec2 describe-internet-gateways --filters "Name=attachment.vpc-id,Values=${vpc}" \
      --query 'InternetGateways[].InternetGatewayId' --output text); do
    ec2 detach-internet-gateway --internet-gateway-id "${igw}" --vpc-id "${vpc}"
    ec2 delete-internet-gateway --internet-gateway-id "${igw}"
  done

  for subnet in $(ec2 describe-subnets --filters "${in_vpc}" --query 'Subnets[].SubnetId' --output text); do
    ec2 delete-subnet --subnet-id "${subnet}"
  done

  for route_table in $(ec2 describe-route-tables --filters "${in_vpc}" \
      --query 'RouteTables[?!(Associations[?Main])].RouteTableId' --output text); do
    ec2 delete-route-table --route-table-id "${route_table}"
  done

  # bbl's security groups reference each other, so no group can be deleted
  # until every group's rules are gone.
  local security_groups
  security_groups="$(ec2 describe-security-groups --filters "${in_vpc}" --query 'SecurityGroups[].GroupId' --output text)"
  for group in ${security_groups}; do
    local ingress egress
    ingress="$(ec2 describe-security-group-rules --filters "Name=group-id,Values=${group}" \
      --query 'SecurityGroupRules[?!IsEgress].SecurityGroupRuleId' --output text)"
    egress="$(ec2 describe-security-group-rules --filters "Name=group-id,Values=${group}" \
      --query 'SecurityGroupRules[?IsEgress].SecurityGroupRuleId' --output text)"
    [[ -z "${ingress}" ]] || ec2 revoke-security-group-ingress --group-id "${group}" --security-group-rule-ids ${ingress} > /dev/null
    [[ -z "${egress}" ]] || ec2 revoke-security-group-egress --group-id "${group}" --security-group-rule-ids ${egress} > /dev/null
  done
  for group in $(ec2 describe-security-groups --filters "${in_vpc}" \
      --query 'SecurityGroups[?GroupName!=`default`].GroupId' --output text); do
    ec2 delete-security-group --group-id "${group}" > /dev/null
  done

  ec2 delete-vpc --vpc-id "${vpc}"
}

delete_env() {
  local env_id="$1"
  echo "Deleting leaked bbl env ${env_id}"

  for vpc in $(ec2 describe-vpcs --filters "Name=tag:Name,Values=${env_id}-vpc" --query 'Vpcs[].VpcId' --output text); do
    delete_vpc "${vpc}"
  done

  for address in $(ec2 describe-addresses --filters "Name=tag:EnvID,Values=${env_id}" \
      --query 'Addresses[].AllocationId' --output text); do
    ec2 release-address --allocation-id "${address}"
  done

  ec2 delete-key-pair --key-name "${env_id}_bosh_vms" > /dev/null

  for key in $(kms list-keys --query 'Keys[].KeyId' --output text); do
    if [[ "$(kms list-resource-tags --key-id "${key}" --query "Tags[?TagKey=='EnvID'].TagValue" --output text 2> /dev/null)" == "${env_id}" ]] \
      && [[ "$(kms describe-key --key-id "${key}" --query KeyMetadata.KeyState --output text)" == Enabled ]]; then
      kms schedule-key-deletion --key-id "${key}" --pending-window-in-days 7 > /dev/null
    fi
  done
}

# bbl-up-aws names every env bbr-sdk-<timestamp>-<hex>. This job shares a
# serial group with the only job that creates them, so any env still here
# has leaked.
env_ids="$(
  {
    ec2 describe-vpcs --filters 'Name=tag:Name,Values=bbr-sdk-20*-vpc' \
      --query 'Vpcs[].Tags[?Key==`Name`].Value[]' --output text | tr '\t' '\n' | sed 's/-vpc$//'
    ec2 describe-addresses --filters 'Name=tag:EnvID,Values=bbr-sdk-20*' \
      --query 'Addresses[].Tags[?Key==`EnvID`].Value[]' --output text | tr '\t' '\n'
    ec2 describe-key-pairs --filters 'Name=key-name,Values=bbr-sdk-20*_bosh_vms' \
      --query 'KeyPairs[].KeyName' --output text | tr '\t' '\n' | sed 's/_bosh_vms$//'
  } | sed '/^$/d' | sort -u
)"

if [[ -z "${env_ids}" ]]; then
  echo "No leaked bbl envs"
  exit 0
fi

for env_id in ${env_ids}; do
  delete_env "${env_id}"
done
