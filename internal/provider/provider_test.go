package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	frameworkprovider "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/ffxfnet/terraform-provider-ffxf/internal/client"
)

func TestProviderMetadata(t *testing.T) {
	provider := &FFXFProvider{version: "1.2.3"}
	var response frameworkprovider.MetadataResponse

	provider.Metadata(context.Background(), frameworkprovider.MetadataRequest{}, &response)

	if response.TypeName != "ffxf" {
		t.Errorf("Metadata() TypeName = %q, want %q", response.TypeName, "ffxf")
	}
	if response.Version != "1.2.3" {
		t.Errorf("Metadata() Version = %q, want %q", response.Version, "1.2.3")
	}
}

func TestProviderSchema(t *testing.T) {
	provider := &FFXFProvider{}
	var response frameworkprovider.SchemaResponse

	provider.Schema(context.Background(), frameworkprovider.SchemaRequest{}, &response)

	for _, name := range []string{"endpoint", "token"} {
		if _, ok := response.Schema.Attributes[name]; !ok {
			t.Errorf("Schema() is missing the %q attribute", name)
		}
	}
}

func TestInstanceResourceMetadata(t *testing.T) {
	instance := NewInstanceResource()
	var response resource.MetadataResponse

	instance.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "ffxf"}, &response)

	if response.TypeName != "ffxf_instance" {
		t.Errorf("Metadata() TypeName = %q, want %q", response.TypeName, "ffxf_instance")
	}
}

func TestVPCResourceMetadata(t *testing.T) {
	vpc := NewVPCResource()
	var response resource.MetadataResponse

	vpc.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "ffxf"}, &response)

	if response.TypeName != "ffxf_vpc" {
		t.Errorf("Metadata() TypeName = %q, want %q", response.TypeName, "ffxf_vpc")
	}
}

func TestProviderConfigureUsesEnvironmentAndExplicitValues(t *testing.T) {
	t.Setenv("FFXF_TOKEN", "environment-token")
	t.Setenv("FFXF_ENDPOINT", "https://environment.example/v1")

	tests := []struct {
		name     string
		token    string
		endpoint string
		wantURL  string
		wantKey  string
	}{
		{
			name:    "environment defaults",
			wantURL: "https://environment.example/v1",
			wantKey: "environment-token",
		},
		{
			name:     "explicit values",
			token:    "configured-token",
			endpoint: "https://configured.example/v1",
			wantURL:  "https://configured.example/v1",
			wantKey:  "configured-token",
		},
		{
			name:    "default endpoint",
			token:   "configured-token",
			wantURL: "https://api.ffxf.net/v1",
			wantKey: "configured-token",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.name == "default endpoint" {
				t.Setenv("FFXF_ENDPOINT", "")
			}
			provider := &FFXFProvider{}
			var response frameworkprovider.ConfigureResponse
			provider.Configure(context.Background(), frameworkprovider.ConfigureRequest{
				Config: newProviderConfig(t, provider, test.endpoint, test.token),
			}, &response)
			if response.Diagnostics.HasError() {
				t.Fatalf("Configure() diagnostics = %v", response.Diagnostics)
			}
			apiClient, ok := response.ResourceData.(*client.Client)
			if !ok {
				t.Fatalf("ResourceData = %T, want *client.Client", response.ResourceData)
			}
			if apiClient.BaseURL != test.wantURL || apiClient.Token != test.wantKey {
				t.Errorf("configured client = (%q, %q), want (%q, %q)", apiClient.BaseURL, apiClient.Token, test.wantURL, test.wantKey)
			}
			if response.DataSourceData != apiClient {
				t.Error("Configure() should provide the same client to data sources")
			}
		})
	}
}

func TestProviderConfigureRequiresToken(t *testing.T) {
	t.Setenv("FFXF_TOKEN", "")
	t.Setenv("FFXF_ENDPOINT", "")

	provider := &FFXFProvider{}
	var response frameworkprovider.ConfigureResponse
	provider.Configure(context.Background(), frameworkprovider.ConfigureRequest{
		Config: newProviderConfig(t, provider, "", ""),
	}, &response)
	if !response.Diagnostics.HasError() {
		t.Fatal("Configure() should report an error when no token is configured")
	}
}

func TestProviderRegistersResourcesAndDataSources(t *testing.T) {
	provider := &FFXFProvider{}
	resources := provider.Resources(context.Background())
	wantResourceNames := map[string]bool{
		"ffxf_instance": false, "ffxf_vpc": false, "ffxf_firewall": false,
		"ffxf_firewall_member": false, "ffxf_load_balancer": false,
		"ffxf_load_balancer_pool": false, "ffxf_load_balancer_listener": false,
		"ffxf_vm_ipv6_address": false, "ffxf_vm_rdns": false, "ffxf_vm_power_state": false,
		"ffxf_vm_reinstall": false, "ffxf_vm_eject_iso": false, "ffxf_vm_backup_restore": false,
		"ffxf_ssh_key": false, "ffxf_vpc_member": false, "ffxf_account_budget": false,
		"ffxf_database": false, "ffxf_database_user": false, "ffxf_database_logical_database": false,
		"ffxf_database_extension": false, "ffxf_database_public_access": false, "ffxf_database_backup": false,
		"ffxf_database_fork": false, "ffxf_database_restore": false, "ffxf_database_detach": false,
		"ffxf_policy": false, "ffxf_role": false, "ffxf_api_key": false, "ffxf_oidc_binding": false,
	}
	if len(resources) != len(wantResourceNames) {
		t.Fatalf("Resources() returned %d entries, want %d", len(resources), len(wantResourceNames))
	}
	for _, newResource := range resources {
		registeredResource := newResource()
		var metadata resource.MetadataResponse
		registeredResource.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "ffxf"}, &metadata)
		if _, ok := wantResourceNames[metadata.TypeName]; !ok {
			t.Errorf("resource type name = %q, want a registered FFXF resource", metadata.TypeName)
		}
		wantResourceNames[metadata.TypeName] = true
	}
	for name, found := range wantResourceNames {
		if !found {
			t.Errorf("Resources() is missing %q", name)
		}
	}

	dataSources := provider.DataSources(context.Background())
	wantNames := map[string]bool{
		"ffxf_region": false, "ffxf_plan": false, "ffxf_image": false,
		"ffxf_firewalls": false, "ffxf_load_balancers": false, "ffxf_load_balancer_metrics": false,
		"ffxf_vms": false, "ffxf_vm_network": false, "ffxf_vm_metrics": false, "ffxf_vm_backups": false, "ffxf_vm_actions": false,
		"ffxf_policies": false, "ffxf_roles": false, "ffxf_oidc_providers": false, "ffxf_api_keys": false,
		"ffxf_plans": false, "ffxf_images": false, "ffxf_vpcs": false, "ffxf_ssh_keys": false,
		"ffxf_account": false, "ffxf_usage": false, "ffxf_runners": false, "ffxf_runner_jobs": false,
		"ffxf_databases": false, "ffxf_database_options": false, "ffxf_database_credentials": false,
		"ffxf_database_backups": false, "ffxf_database_metrics": false, "ffxf_database_queries": false,
	}
	if len(dataSources) != len(wantNames) {
		t.Fatalf("DataSources() returned %d entries, want %d", len(dataSources), len(wantNames))
	}
	for _, newDataSource := range dataSources {
		dataSource := newDataSource()
		var metadata datasource.MetadataResponse
		dataSource.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "ffxf"}, &metadata)
		if _, ok := wantNames[metadata.TypeName]; !ok {
			t.Errorf("data source type name = %q, want a registered FFXF data source", metadata.TypeName)
		}
		wantNames[metadata.TypeName] = true

		var configureResponse datasource.ConfigureResponse
		apiClient := client.NewClient("https://example.test/v1", "token")
		configurableDataSource, ok := dataSource.(datasource.DataSourceWithConfigure)
		if !ok {
			t.Fatalf("%s does not implement DataSourceWithConfigure", metadata.TypeName)
		}
		configurableDataSource.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: apiClient}, &configureResponse)
		if configureResponse.Diagnostics.HasError() {
			t.Errorf("%s Configure() diagnostics = %v", metadata.TypeName, configureResponse.Diagnostics)
		}
	}
	for name, found := range wantNames {
		if !found {
			t.Errorf("DataSources() is missing %q", name)
		}
	}
}

func newProviderConfig(t *testing.T, provider *FFXFProvider, endpoint, token string) tfsdk.Config {
	t.Helper()
	ctx := context.Background()
	var schemaResponse frameworkprovider.SchemaResponse
	provider.Schema(ctx, frameworkprovider.SchemaRequest{}, &schemaResponse)
	objectType, ok := schemaResponse.Schema.Type().TerraformType(ctx).(tftypes.Object)
	if !ok {
		t.Fatalf("provider schema type = %T, want tftypes.Object", schemaResponse.Schema.Type().TerraformType(ctx))
	}
	values := map[string]tftypes.Value{
		"endpoint": tftypes.NewValue(objectType.AttributeTypes["endpoint"], nil),
		"token":    tftypes.NewValue(objectType.AttributeTypes["token"], nil),
	}
	if endpoint != "" {
		values["endpoint"] = tftypes.NewValue(objectType.AttributeTypes["endpoint"], endpoint)
	}
	if token != "" {
		values["token"] = tftypes.NewValue(objectType.AttributeTypes["token"], token)
	}
	return tfsdk.Config{Raw: tftypes.NewValue(objectType, values), Schema: schemaResponse.Schema}
}
