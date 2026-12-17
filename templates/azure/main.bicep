param adminUser string
param vmName string
param location string
param storageName string
param sku string
param diskGiB int
param publicKey string
param adminCIDR string
param gameCIDR string
@allowed(['java', 'bedrock'])
param edition string
param netherNet bool = false

var bedrock = edition == 'bedrock'
var tags = { lazyminecraft: 'dedicated' }
var rules = concat([
  { name: 'ssh', source: adminCIDR, protocol: 'Tcp', port: '22' }
  { name: 'game', source: gameCIDR, protocol: bedrock ? 'Udp' : 'Tcp', port: bedrock ? '19132' : '25565' }
], bedrock && netherNet ? [{ name: 'signaling', source: gameCIDR, protocol: 'Tcp', port: '19132' }] : [])
resource nsg 'Microsoft.Network/networkSecurityGroups@2024-05-01' = {
  name: '${vmName}-nsg'
  location: location
  properties: {
    securityRules: [for (rule, i) in rules: {
      name: rule.name
      properties: {
        access: 'Allow'
        direction: 'Inbound'
        priority: 100 + i
        protocol: rule.protocol
        sourceAddressPrefix: rule.source
        sourcePortRange: '*'
        destinationAddressPrefix: '*'
        destinationPortRange: rule.port
      }
    }]
  }
}
resource network 'Microsoft.Network/virtualNetworks@2024-05-01' = {
  name: '${vmName}-network'
  location: location
  properties: {
    addressSpace: { addressPrefixes: ['10.31.0.0/16'] }
    subnets: [{ name: 'game', properties: { addressPrefix: '10.31.0.0/24' } }]
  }
}
resource ip 'Microsoft.Network/publicIPAddresses@2024-05-01' = {
  name: '${vmName}-ip'
  location: location
  sku: { name: 'Standard' }
  properties: { publicIPAllocationMethod: 'Static' }
}
resource nic 'Microsoft.Network/networkInterfaces@2024-05-01' = {
  name: '${vmName}-nic'
  location: location
  properties: {
    networkSecurityGroup: { id: nsg.id }
    ipConfigurations: [{
      name: 'primary'
      properties: {
        subnet: { id: network.properties.subnets[0].id }
        publicIPAddress: { id: ip.id }
        privateIPAllocationMethod: 'Dynamic'
      }
    }]
  }
}
resource disk 'Microsoft.Compute/disks@2024-03-02' = {
  name: '${vmName}-worlds'
  location: location
  sku: { name: 'StandardSSD_LRS' }
  properties: {
    creationData: { createOption: 'Empty' }
    diskSizeGB: diskGiB
  }
}
resource vm 'Microsoft.Compute/virtualMachines@2024-07-01' = {
  name: vmName
  location: location
  tags: tags
  identity: { type: 'SystemAssigned' }
  properties: {
    hardwareProfile: { vmSize: sku }
    networkProfile: { networkInterfaces: [{ id: nic.id }] }
    storageProfile: {
      imageReference: {
        publisher: 'Canonical'
        offer: 'ubuntu-24_04-lts'
        sku: 'server'
        version: 'latest'
      }
      osDisk: {
        createOption: 'FromImage'
        managedDisk: { storageAccountType: 'StandardSSD_LRS' }
      }
      dataDisks: [{
        lun: 0
        name: disk.name
        createOption: 'Attach'
        managedDisk: { id: disk.id }
        deleteOption: 'Detach'
      }]
    }
    osProfile: {
      computerName: vmName
      adminUsername: adminUser
      customData: base64(replace(loadTextContent('cloud-init.yaml'), 'mcadmin', adminUser))
      linuxConfiguration: {
        disablePasswordAuthentication: true
        ssh: { publicKeys: [{ path: '/home/${adminUser}/.ssh/authorized_keys', keyData: publicKey }] }
      }
    }
  }
}
resource storage 'Microsoft.Storage/storageAccounts@2023-05-01' = {
  name: storageName
  location: location
  kind: 'StorageV2'
  sku: { name: 'Standard_LRS' }
  properties: {
    minimumTlsVersion: 'TLS1_2'
    supportsHttpsTrafficOnly: true
    allowBlobPublicAccess: false
    allowSharedKeyAccess: false
  }
}
resource blobs 'Microsoft.Storage/storageAccounts/blobServices@2023-05-01' = {
  parent: storage
  name: 'default'
  properties: { deleteRetentionPolicy: { enabled: true, days: 14 } }
}
resource backups 'Microsoft.Storage/storageAccounts/blobServices/containers@2023-05-01' = {
  parent: blobs
  name: 'backups'
  properties: { publicAccess: 'None' }
}
var role = subscriptionResourceId('Microsoft.Authorization/roleDefinitions', 'ba92f5b4-2d11-453d-a403-e96b0029c9fe')
resource permissions 'Microsoft.Authorization/roleAssignments@2022-04-01' = {
  scope: backups
  name: guid(backups.id, vm.id, role)
  properties: {
    principalType: 'ServicePrincipal'
    principalId: vm.identity.principalId
    roleDefinitionId: role
  }
}
output address string = ip.properties.ipAddress
