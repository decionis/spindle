// Spindle gateway hosting: one Ubuntu 24.04 VM running deploy/judge's compose
// stack, with /data on its own managed disk. Resource-group scope. Re-running
// with the same parameters changes nothing. See README.md.
targetScope = 'resourceGroup'

@description('Azure region. Defaults to the resource group location.')
param location string = resourceGroup().location

@description('Prefix for resource names.')
@minLength(3)
@maxLength(16)
param namePrefix string = 'spindle'

@description('VM size. A small burstable size is enough for one gateway.')
param vmSize string = 'Standard_B2als_v2'

@description('Size of the separate data disk that holds /data (SQLite and backups).')
@minValue(16)
param dataDiskSizeGB int = 32

@description('Local admin user. There is no inbound SSH; this account exists only because Azure requires one.')
param adminUsername string = 'spindleadmin'

@description('SSH PUBLIC key for the admin user. Public keys are not secrets. Port 22 is closed, so the matching private key is not needed.')
param adminSshPublicKey string

@description('Git repository the VM clones for the compose files and scripts.')
param repoUrl string = 'https://github.com/decionis/spindle'

@description('Existing Azure DNS zone in this resource group, for example decionis.com. Leave empty to skip the DNS record and add it at your own DNS provider.')
param dnsZoneName string = ''

@description('Record name inside the zone. spindle + decionis.com = spindle.decionis.com.')
param dnsRecordName string = 'spindle'

var vmName = '${namePrefix}-vm'
var cloudInit = replace(loadTextContent('cloud-init.yaml'), '__REPO_URL__', repoUrl)

resource nsg 'Microsoft.Network/networkSecurityGroups@2023-11-01' = {
  name: '${namePrefix}-nsg'
  location: location
  properties: {
    securityRules: [
      {
        name: 'allow-https'
        properties: {
          priority: 100
          direction: 'Inbound'
          access: 'Allow'
          protocol: 'Tcp'
          sourceAddressPrefix: '*'
          sourcePortRange: '*'
          destinationAddressPrefix: '*'
          destinationPortRange: '443'
        }
      }
      {
        // Only certbot's standalone challenge listens here, for issue and renewal.
        name: 'allow-http-certbot'
        properties: {
          priority: 110
          direction: 'Inbound'
          access: 'Allow'
          protocol: 'Tcp'
          sourceAddressPrefix: '*'
          sourcePortRange: '*'
          destinationAddressPrefix: '*'
          destinationPortRange: '80'
        }
      }
    ]
  }
}

resource vnet 'Microsoft.Network/virtualNetworks@2023-11-01' = {
  name: '${namePrefix}-vnet'
  location: location
  properties: {
    addressSpace: { addressPrefixes: ['10.40.0.0/24'] }
    subnets: [
      {
        name: 'default'
        properties: {
          addressPrefix: '10.40.0.0/24'
          networkSecurityGroup: { id: nsg.id }
        }
      }
    ]
  }
}

resource pip 'Microsoft.Network/publicIPAddresses@2023-11-01' = {
  name: '${namePrefix}-ip'
  location: location
  sku: { name: 'Standard' }
  properties: {
    publicIPAllocationMethod: 'Static'
    publicIPAddressVersion: 'IPv4'
  }
}

resource nic 'Microsoft.Network/networkInterfaces@2023-11-01' = {
  name: '${namePrefix}-nic'
  location: location
  properties: {
    ipConfigurations: [
      {
        name: 'ipconfig1'
        properties: {
          subnet: { id: '${vnet.id}/subnets/default' }
          privateIPAllocationMethod: 'Dynamic'
          publicIPAddress: { id: pip.id }
        }
      }
    ]
  }
}

// The data disk is its own resource so the VM can be deleted and rebuilt
// without losing /data.
resource dataDisk 'Microsoft.Compute/disks@2023-10-02' = {
  name: '${namePrefix}-data'
  location: location
  sku: { name: 'StandardSSD_LRS' }
  properties: {
    creationData: { createOption: 'Empty' }
    diskSizeGB: dataDiskSizeGB
  }
}

resource vm 'Microsoft.Compute/virtualMachines@2023-09-01' = {
  name: vmName
  location: location
  properties: {
    hardwareProfile: { vmSize: vmSize }
    osProfile: {
      computerName: vmName
      adminUsername: adminUsername
      // customData cannot be changed on an existing VM. After editing
      // cloud-init.yaml, delete the VM (not the data disk) and redeploy.
      customData: base64(cloudInit)
      linuxConfiguration: {
        disablePasswordAuthentication: true
        ssh: {
          publicKeys: [
            {
              path: '/home/${adminUsername}/.ssh/authorized_keys'
              keyData: adminSshPublicKey
            }
          ]
        }
      }
    }
    storageProfile: {
      imageReference: {
        publisher: 'Canonical'
        offer: 'ubuntu-24_04-lts'
        sku: 'server'
        version: 'latest'
      }
      osDisk: {
        createOption: 'FromImage'
        deleteOption: 'Delete'
        managedDisk: { storageAccountType: 'StandardSSD_LRS' }
      }
      dataDisks: [
        {
          lun: 0
          createOption: 'Attach'
          deleteOption: 'Detach'
          managedDisk: { id: dataDisk.id }
        }
      ]
    }
    networkProfile: {
      networkInterfaces: [
        {
          id: nic.id
          properties: { deleteOption: 'Delete' }
        }
      ]
    }
    diagnosticsProfile: {
      bootDiagnostics: { enabled: true }
    }
  }
}

resource zone 'Microsoft.Network/dnsZones@2018-05-01' existing = if (!empty(dnsZoneName)) {
  name: dnsZoneName
}

resource aRecord 'Microsoft.Network/dnsZones/A@2018-05-01' = if (!empty(dnsZoneName)) {
  parent: zone
  name: dnsRecordName
  properties: {
    TTL: 300
    ARecords: [{ ipv4Address: pip.properties.ipAddress }]
  }
}

output publicIp string = pip.properties.ipAddress
output vmName string = vm.name
output dataDiskName string = dataDisk.name
output dnsRecord string = empty(dnsZoneName) ? 'not managed here: add an A record ${dnsRecordName} -> ${pip.properties.ipAddress} at your DNS provider' : '${dnsRecordName}.${dnsZoneName} -> ${pip.properties.ipAddress}'
