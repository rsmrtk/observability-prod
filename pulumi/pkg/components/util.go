package components

import (
	"fmt"
	"net"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

// SubnetCIDR еквівалент cidrsubnet(cidr, newbits, n) із Terraform.
func SubnetCIDR(cidr string, newbits, n int) (string, error) {
	_, ipnet, err := net.ParseCIDR(cidr)
	if err != nil {
		return "", err
	}
	ones, bits := ipnet.Mask.Size()
	if ones+newbits > bits || n >= 1<<newbits {
		return "", fmt.Errorf("cidr %s: недостатньо біт для /%d №%d", cidr, ones+newbits, n)
	}
	ip := ipnet.IP.To4()
	base := uint32(ip[0])<<24 | uint32(ip[1])<<16 | uint32(ip[2])<<8 | uint32(ip[3])
	base += uint32(n) << uint(bits-ones-newbits)
	return fmt.Sprintf("%d.%d.%d.%d/%d", byte(base>>24), byte(base>>16), byte(base>>8), byte(base), ones+newbits), nil
}

func nameTag(name string, extra map[string]string) pulumi.StringMap {
	m := pulumi.StringMap{"Name": pulumi.String(name)}
	for k, v := range extra {
		m[k] = pulumi.String(v)
	}
	return m
}
