package edgeservices_test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/acctest"
	edgeservicestestfuncs "github.com/scaleway/terraform-provider-scaleway/v2/internal/services/edgeservices/testfuncs"
	objectchecks "github.com/scaleway/terraform-provider-scaleway/v2/internal/services/object/testfuncs"
)

func TestAccEdgeServicesBackend_Basic(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy: resource.ComposeTestCheckFunc(
			edgeservicestestfuncs.CheckEdgeServicesBackendDestroy(tt),
			objectchecks.IsBucketDestroyed(tt),
		),
		Steps: []resource.TestStep{
			{
				Config: `
					resource "scaleway_account_project" "main" {
					  name = "tf_tests_edge_services_project_backend-basic"
					}

					resource "scaleway_edge_services_plan" "main" {
					  name       = "starter"
					  project_id = scaleway_account_project.main.id
					}

					resource "scaleway_edge_services_pipeline" "main" {
					  name        = "my-edge_services-pipeline"
					  description = "pipeline description"
					  depends_on  = [scaleway_edge_services_plan.main]
					  project_id  = scaleway_account_project.main.id
					}

					resource "scaleway_object_bucket" "main" {
					  name = "tf-test-scaleway-object-bucket-basic-edgeservices"
					  tags = {
						foo = "bar"
					  }
					  project_id = scaleway_account_project.main.id
					}

					resource "scaleway_edge_services_backend_stage" "main" {
                      pipeline_id = scaleway_edge_services_pipeline.main.id
					  s3_backend_config {
						bucket_name   = scaleway_object_bucket.main.name
						bucket_region = "fr-par"
					  }
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					edgeservicestestfuncs.CheckEdgeServicesBackendExists(tt, "scaleway_edge_services_backend_stage.main"),
					resource.TestCheckResourceAttrPair(
						"scaleway_edge_services_pipeline.main", "id",
						"scaleway_edge_services_backend_stage.main", "pipeline_id"),
					resource.TestCheckResourceAttr("scaleway_edge_services_backend_stage.main", "s3_backend_config.0.is_website", "false"),
					resource.TestCheckResourceAttr("scaleway_edge_services_backend_stage.main", "s3_backend_config.0.bucket_region", "fr-par"),
					resource.TestCheckResourceAttrSet("scaleway_edge_services_backend_stage.main", "s3_backend_config.0.bucket_name"),
					resource.TestCheckResourceAttrSet("scaleway_edge_services_backend_stage.main", "created_at"),
					resource.TestCheckResourceAttrSet("scaleway_edge_services_backend_stage.main", "updated_at"),
				),
			},
			{
				ResourceName:      "scaleway_edge_services_backend_stage.main",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccEdgeServicesBackend_LB(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             edgeservicestestfuncs.CheckEdgeServicesBackendDestroy(tt),
		Steps: []resource.TestStep{
			{
				Config: `
					resource "scaleway_account_project" "main" {
					  name = "tf_tests_edge_services_project_backend-lb"
					}

					resource "scaleway_edge_services_plan" "main" {
					  name       = "starter"
					  project_id = scaleway_account_project.main.id
					}

					resource "scaleway_lb_ip" "lb_ip" {
					  project_id = scaleway_account_project.main.id
					}

					resource "scaleway_lb" "lb01" {
					  name       = "lb_name"
					  ip_id      = scaleway_lb_ip.lb_ip.id
					  type       = "LB-S"
					  project_id = scaleway_account_project.main.id
					}

					resource "scaleway_lb_backend" "bck01" {
					  lb_id            = scaleway_lb.lb01.id
					  name             = "backend"
					  forward_protocol = "http"
					  forward_port     = 80
					  ssl_bridging     = true

					  health_check_http {
						uri    = "/healthcheck"
						method = "GET"
						code   = 200
					  }
					}

					resource "scaleway_lb_frontend" "frt01" {
					  lb_id        = scaleway_lb.lb01.id
					  backend_id   = scaleway_lb_backend.bck01.id
					  name         = "frontend"
					  inbound_port = "443"
					  certificate_ids = [
						scaleway_lb_certificate.cert01.id,
					  ]
					}

					resource "scaleway_lb_certificate" "cert01" {
					  lb_id = scaleway_lb.lb01.id
					  name  = "test-cert"
					  letsencrypt {
						common_name = "${replace(scaleway_lb_ip.lb_ip.ip_address, ".", "-")}.lb.${scaleway_lb.lb01.region}.scw.cloud"
					  }
					}

					resource "scaleway_edge_services_pipeline" "main" {
					  name        = "my-edge_services-pipeline"
					  description = "pipeline description"
					  depends_on  = [scaleway_edge_services_plan.main]
					  project_id  = scaleway_account_project.main.id
					}

					resource "scaleway_edge_services_backend_stage" "main" {
                      pipeline_id = scaleway_edge_services_pipeline.main.id
					  lb_backend_config {
					    lb_config {
						  id          = scaleway_lb.lb01.id
						  frontend_id = scaleway_lb_frontend.frt01.id
						  is_ssl      = true
					    }
					  }
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					edgeservicestestfuncs.CheckEdgeServicesBackendExists(tt, "scaleway_edge_services_backend_stage.main"),
					resource.TestCheckResourceAttrPair(
						"scaleway_edge_services_backend_stage.main", "lb_backend_config.0.lb_config.0.id",
						"scaleway_lb.lb01", "id"),
					resource.TestCheckResourceAttrPair(
						"scaleway_edge_services_backend_stage.main", "lb_backend_config.0.lb_config.0.frontend_id",
						"scaleway_lb_frontend.frt01", "id"),
					resource.TestCheckResourceAttrPair(
						"scaleway_edge_services_pipeline.main", "id",
						"scaleway_edge_services_backend_stage.main", "pipeline_id"),
					resource.TestCheckResourceAttr("scaleway_edge_services_backend_stage.main", "lb_backend_config.0.lb_config.0.is_ssl", "true"),
					resource.TestCheckResourceAttr("scaleway_edge_services_backend_stage.main", "lb_backend_config.0.lb_config.0.has_websocket", "false"),
					resource.TestCheckResourceAttr("scaleway_edge_services_backend_stage.main", "lb_backend_config.0.lb_config.0.zone", "fr-par-1"),
					resource.TestCheckResourceAttr("scaleway_edge_services_backend_stage.main", "lb_backend_config.0.health_check_mode", "tcp"),
					resource.TestCheckResourceAttrSet("scaleway_edge_services_backend_stage.main", "created_at"),
					resource.TestCheckResourceAttrSet("scaleway_edge_services_backend_stage.main", "updated_at"),
				),
			},
			{
				Config: `
					resource "scaleway_account_project" "main" {
					  name = "tf_tests_edge_services_project_backend-lb"
					}

					resource "scaleway_edge_services_plan" "main" {
					  name       = "starter"
					  project_id = scaleway_account_project.main.id
					}

					resource "scaleway_lb_ip" "lb_ip" {
					  project_id = scaleway_account_project.main.id
					}

					resource "scaleway_lb" "lb01" {
					  name       = "lb_name"
					  ip_id      = scaleway_lb_ip.lb_ip.id
					  type       = "LB-S"
					  project_id = scaleway_account_project.main.id
					}

					resource "scaleway_lb_backend" "bck01" {
					  lb_id            = scaleway_lb.lb01.id
					  name             = "backend"
					  forward_protocol = "http"
					  forward_port     = 80
					  ssl_bridging     = true

					  health_check_http {
						uri    = "/healthcheck"
						method = "GET"
						code   = 200
					  }
					}

					resource "scaleway_lb_frontend" "frt01" {
					  lb_id        = scaleway_lb.lb01.id
					  backend_id   = scaleway_lb_backend.bck01.id
					  name         = "frontend"
					  inbound_port = "443"
					  certificate_ids = [
						scaleway_lb_certificate.cert01.id,
					  ]
					}

					resource "scaleway_lb_certificate" "cert01" {
					  lb_id = scaleway_lb.lb01.id
					  name  = "test-cert"
					  letsencrypt {
						common_name = "${replace(scaleway_lb_ip.lb_ip.ip_address, ".", "-")}.lb.${scaleway_lb.lb01.region}.scw.cloud"
					  }
					}

					resource "scaleway_edge_services_pipeline" "main" {
					  name        = "my-edge_services-pipeline"
					  description = "pipeline description"
					  depends_on  = [scaleway_edge_services_plan.main]
					  project_id  = scaleway_account_project.main.id
					}

					resource "scaleway_edge_services_backend_stage" "main" {
                      pipeline_id = scaleway_edge_services_pipeline.main.id
					  lb_backend_config {
					    lb_config {
						  id            = scaleway_lb.lb01.id
						  frontend_id   = scaleway_lb_frontend.frt01.id
						  is_ssl        = true
						  has_websocket = true
					    }
					    health_check_mode = "http"
					  }
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					edgeservicestestfuncs.CheckEdgeServicesBackendExists(tt, "scaleway_edge_services_backend_stage.main"),
					resource.TestCheckResourceAttrPair(
						"scaleway_edge_services_backend_stage.main", "lb_backend_config.0.lb_config.0.id",
						"scaleway_lb.lb01", "id"),
					resource.TestCheckResourceAttrPair(
						"scaleway_edge_services_backend_stage.main", "lb_backend_config.0.lb_config.0.frontend_id",
						"scaleway_lb_frontend.frt01", "id"),
					resource.TestCheckResourceAttrPair(
						"scaleway_edge_services_pipeline.main", "id",
						"scaleway_edge_services_backend_stage.main", "pipeline_id"),
					resource.TestCheckResourceAttr("scaleway_edge_services_backend_stage.main", "lb_backend_config.0.lb_config.0.is_ssl", "true"),
					resource.TestCheckResourceAttr("scaleway_edge_services_backend_stage.main", "lb_backend_config.0.lb_config.0.has_websocket", "true"),
					resource.TestCheckResourceAttr("scaleway_edge_services_backend_stage.main", "lb_backend_config.0.lb_config.0.zone", "fr-par-1"),
					resource.TestCheckResourceAttr("scaleway_edge_services_backend_stage.main", "lb_backend_config.0.health_check_mode", "http"),
					resource.TestCheckResourceAttrSet("scaleway_edge_services_backend_stage.main", "created_at"),
					resource.TestCheckResourceAttrSet("scaleway_edge_services_backend_stage.main", "updated_at"),
				),
			},
		},
	})
}

func TestAccEdgeServicesBackend_Container(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             edgeservicestestfuncs.CheckEdgeServicesBackendDestroy(tt),
		Steps: []resource.TestStep{
			{
				Config: `
					resource "scaleway_account_project" "main" {
					  name = "tf_tests_edge_services_project_backend-container"
					}

					resource "scaleway_edge_services_plan" "main" {
					  name       = "starter"
					  project_id = scaleway_account_project.main.id
					}

					resource "scaleway_container_namespace" "main" {
					  name       = "tf-tests-es-backend-container"
					  project_id = scaleway_account_project.main.id
					}

					resource "scaleway_container" "main" {
					  namespace_id = scaleway_container_namespace.main.id
					  name         = "tf-tests-es-backend-container"
					  image        = "nginx:1.29.4-alpine"
					  port         = 80
					}

					resource "scaleway_edge_services_pipeline" "main" {
					  name        = "my-edge_services-pipeline"
					  description = "pipeline description"
					  depends_on  = [scaleway_edge_services_plan.main]
					  project_id  = scaleway_account_project.main.id
					}

					resource "scaleway_edge_services_backend_stage" "main" {
					  pipeline_id = scaleway_edge_services_pipeline.main.id
					  container_backend_config {
					    container_id = scaleway_container.main.id
					  }
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					edgeservicestestfuncs.CheckEdgeServicesBackendExists(tt, "scaleway_edge_services_backend_stage.main"),
					resource.TestCheckResourceAttrPair(
						"scaleway_edge_services_pipeline.main", "id",
						"scaleway_edge_services_backend_stage.main", "pipeline_id"),
					resource.TestCheckResourceAttrPair(
						"scaleway_edge_services_backend_stage.main", "container_backend_config.0.container_id",
						"scaleway_container.main", "id"),
					resource.TestCheckResourceAttr("scaleway_edge_services_backend_stage.main", "container_backend_config.0.region", "fr-par"),
					resource.TestCheckResourceAttrSet("scaleway_edge_services_backend_stage.main", "created_at"),
					resource.TestCheckResourceAttrSet("scaleway_edge_services_backend_stage.main", "updated_at"),
				),
			},
			{
				ResourceName:      "scaleway_edge_services_backend_stage.main",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccEdgeServicesBackend_ChangeType(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy: resource.ComposeTestCheckFunc(
			edgeservicestestfuncs.CheckEdgeServicesBackendDestroy(tt),
			edgeservicestestfuncs.CheckEdgeServicesDNSDestroy(tt),
			objectchecks.IsBucketDestroyed(tt),
		),
		Steps: []resource.TestStep{
			{
				Config: `
					resource "scaleway_object_bucket" "main" {
					  name       = "tf-test-es-backend-change-type"
					}

					resource "scaleway_container_namespace" "main" {
					  name       = "tf-tests-es-backend-change-type"
					}

					resource "scaleway_container" "main" {
					  namespace_id = scaleway_container_namespace.main.id
					  name         = "tf-tests-es-backend-change-type"
					  image        = "nginx:1.29.4-alpine"
					  port         = 80
					}

					resource "scaleway_edge_services_pipeline" "main" {
					  name        = "tf-tests-es-backend-change-type"
					  description = "pipeline description"
					}

					resource "scaleway_edge_services_backend_stage" "main" {
					  pipeline_id = scaleway_edge_services_pipeline.main.id
					  s3_backend_config {
						bucket_name   = scaleway_object_bucket.main.name
						bucket_region = "fr-par"
					  }

					  lifecycle {
						create_before_destroy = true
					  }
					}

					resource "scaleway_edge_services_dns_stage" "main" {
					  pipeline_id      = scaleway_edge_services_pipeline.main.id
					  backend_stage_id = scaleway_edge_services_backend_stage.main.id
					  fqdns            = ["backend-change-type.example.fr"]
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					edgeservicestestfuncs.CheckEdgeServicesBackendExists(tt, "scaleway_edge_services_backend_stage.main"),
					resource.TestCheckResourceAttr("scaleway_edge_services_backend_stage.main", "s3_backend_config.#", "1"),
					resource.TestCheckResourceAttrPair(
						"scaleway_edge_services_backend_stage.main", "id",
						"scaleway_edge_services_dns_stage.main", "backend_stage_id"),
				),
			},
			{
				Config: `
					resource "scaleway_object_bucket" "main" {
					  name       = "tf-test-es-backend-change-type"
					}

					resource "scaleway_container_namespace" "main" {
					  name       = "tf-tests-es-backend-change-type"
					}

					resource "scaleway_container" "main" {
					  namespace_id = scaleway_container_namespace.main.id
					  name         = "tf-tests-es-backend-change-type"
					  image        = "nginx:1.29.4-alpine"
					  port         = 80
					}

					resource "scaleway_edge_services_pipeline" "main" {
					  name        = "tf-tests-es-backend-change-type"
					  description = "pipeline description"
					}

					resource "scaleway_edge_services_backend_stage" "main" {
					  pipeline_id = scaleway_edge_services_pipeline.main.id
					  container_backend_config {
						container_id = scaleway_container.main.id
					  }

					  lifecycle {
						create_before_destroy = true
					  }
					}

					resource "scaleway_edge_services_dns_stage" "main" {
					  pipeline_id      = scaleway_edge_services_pipeline.main.id
					  backend_stage_id = scaleway_edge_services_backend_stage.main.id
					  fqdns            = ["backend-change-type.example.fr"]
					}
				`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("scaleway_edge_services_backend_stage.main", plancheck.ResourceActionReplace),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					edgeservicestestfuncs.CheckEdgeServicesBackendExists(tt, "scaleway_edge_services_backend_stage.main"),
					resource.TestCheckResourceAttr("scaleway_edge_services_backend_stage.main", "s3_backend_config.#", "0"),
					resource.TestCheckResourceAttrPair(
						"scaleway_edge_services_backend_stage.main", "container_backend_config.0.container_id",
						"scaleway_container.main", "id"),
					resource.TestCheckResourceAttrPair(
						"scaleway_edge_services_backend_stage.main", "id",
						"scaleway_edge_services_dns_stage.main", "backend_stage_id"),
				),
			},
		},
	})
}

func TestAccEdgeServicesBackend_Function(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             edgeservicestestfuncs.CheckEdgeServicesBackendDestroy(tt),
		Steps: []resource.TestStep{
			{
				Config: `
					resource "scaleway_account_project" "main" {
					  name = "tf_tests_edge_services_project_backend-function"
					}

					resource "scaleway_edge_services_plan" "main" {
					  name       = "starter"
					  project_id = scaleway_account_project.main.id
					}

					resource "scaleway_function_namespace" "main" {
					  name       = "tf-tests-es-backend-function"
					  project_id = scaleway_account_project.main.id
					}

					resource "scaleway_function" "main" {
					  namespace_id = scaleway_function_namespace.main.id
					  name         = "tf-tests-es-backend-function"
					  runtime      = "node22"
					  privacy      = "private"
					  handler      = "handler.handle"
					}

					resource "scaleway_edge_services_pipeline" "main" {
					  name        = "my-edge_services-pipeline"
					  description = "pipeline description"
					  depends_on  = [scaleway_edge_services_plan.main]
					  project_id  = scaleway_account_project.main.id
					}

					resource "scaleway_edge_services_backend_stage" "main" {
					  pipeline_id = scaleway_edge_services_pipeline.main.id
					  function_backend_config {
					    function_id = scaleway_function.main.id
					  }
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					edgeservicestestfuncs.CheckEdgeServicesBackendExists(tt, "scaleway_edge_services_backend_stage.main"),
					resource.TestCheckResourceAttrPair(
						"scaleway_edge_services_pipeline.main", "id",
						"scaleway_edge_services_backend_stage.main", "pipeline_id"),
					resource.TestCheckResourceAttrPair(
						"scaleway_edge_services_backend_stage.main", "function_backend_config.0.function_id",
						"scaleway_function.main", "id"),
					resource.TestCheckResourceAttr("scaleway_edge_services_backend_stage.main", "function_backend_config.0.region", "fr-par"),
					resource.TestCheckResourceAttrSet("scaleway_edge_services_backend_stage.main", "created_at"),
					resource.TestCheckResourceAttrSet("scaleway_edge_services_backend_stage.main", "updated_at"),
				),
			},
			{
				ResourceName:      "scaleway_edge_services_backend_stage.main",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}
