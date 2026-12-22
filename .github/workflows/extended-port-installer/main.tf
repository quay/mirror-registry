terraform {
  required_providers {
    google = {
      source  = "hashicorp/google"
      version = "6.18.1"
    }
  }
}


variable "SSH_PUBLIC_KEY" {
  type = string
}

variable "RESOURCE_SUFFIX" {
  description = "Distinct resource names and firewall tags for jobs sharing this context"
  type        = string
  default     = "extended-port"
}

provider "google" {

  project = "quay-devel"
  region  = "us-central1"
  zone    = "us-central1-c"

}

resource "google_compute_network" "vpc_network_extended_port" {
  name = "terraform-network-${var.RESOURCE_SUFFIX}"
}

resource "google_compute_instance" "vm_instance_extended_port" {
  name         = "mirror-ci-rhel-${var.RESOURCE_SUFFIX}"
  machine_type = "e2-standard-4"

  boot_disk {
    initialize_params {
      image = "rhel-9"
      size  = 100
    }
  }

  tags = ["mirror-ci-rhel-${var.RESOURCE_SUFFIX}"]

  network_interface {
    network = google_compute_network.vpc_network_extended_port.name
    access_config {
    }
  }

  metadata = {
    ssh-keys = "ci-user:${var.SSH_PUBLIC_KEY}"
  }

  service_account {
    scopes = []
  }

  scheduling {
    max_run_duration {
      seconds = 7200
    }
    instance_termination_action = "DELETE"
  }
}

resource "google_compute_firewall" "ssh-rule-extended-port" {
  name    = "vm-ssh-${var.RESOURCE_SUFFIX}"
  network = google_compute_network.vpc_network_extended_port.name
  allow {
    protocol = "tcp"
    ports    = ["22", "80", "8080", "443", "8443", "9443"]
  }
  allow {
    protocol = "icmp"
  }
  target_tags   = ["mirror-ci-rhel-${var.RESOURCE_SUFFIX}"]
  source_ranges = ["0.0.0.0/0"]
}

output "ip" {
  value = google_compute_instance.vm_instance_extended_port.network_interface.0.access_config.0.nat_ip
}
